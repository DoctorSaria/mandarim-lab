package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/gametranslator"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/srs"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/internal/translator"
)

type mockSyncController struct {
	status localdb.SyncStatus
}

func (m *mockSyncController) Status() localdb.SyncStatus        { return m.status }
func (m *mockSyncController) SyncNow(_ context.Context) error { return nil }
func (m *mockSyncController) Trigger()                        {}

type mockAPIStore struct {
	known          *dictionary.UserKnownSnapshot
	hanziDetails   map[string]supabase.HanziDetail
	settings       domain.UserSettings
	studyCard      *supabase.StudyCard
	mineHanziCalls int
	mineVocabCalls int
	loadKnownCalls int
	reviewCalls    int
}

func (m *mockAPIStore) GetHanziDetail(_ context.Context, _, literal string) (supabase.HanziDetail, error) {
	if d, ok := m.hanziDetails[literal]; ok {
		return d, nil
	}
	return supabase.HanziDetail{}, domain.ErrNotFound
}

func (m *mockAPIStore) LoadUserKnownSnapshot(_ context.Context, _ string) (*dictionary.UserKnownSnapshot, error) {
	m.loadKnownCalls++
	return m.known, nil
}

func (m *mockAPIStore) MineHanzi(_ context.Context, _ string, req supabase.MineHanziRequest, _ *domain.Hanzi) (supabase.MineHanziResult, error) {
	m.mineHanziCalls++
	m.known.Hanzi[req.Literal] = dictionary.CardSummary{
		CardID:    "card-new-hanzi",
		State:     domain.FSRSStateNew,
		Reps:      0,
		Stability: 0,
	}
	return supabase.MineHanziResult{
		Literal: req.Literal,
		CardIDs: []string{"card-new-hanzi"},
		Created: 1,
	}, nil
}

func (m *mockAPIStore) MineVocab(_ context.Context, _ string, req supabase.MineVocabRequest, engine *dictionary.Engine) (supabase.MineVocabResult, error) {
	m.mineVocabCalls++
	m.known.VocabBySimplified[req.Simplified] = dictionary.CardSummary{
		CardID: "card-new-vocab",
		State:  domain.FSRSStateNew,
	}
	if engine != nil {
		engine.RegisterVocab(domain.VocabItem{
			ID:         "v-mined",
			Simplified: req.Simplified,
			Pinyin:     "hěnkuài",
			PoSTags:    []string{"副"},
			MeaningsEN: []string{"very fast"},
		})
	}
	return supabase.MineVocabResult{
		VocabID:       "v-mined",
		Simplified:    req.Simplified,
		CardIDs:       []string{"card-new-vocab"},
		Created:       1,
		EnqueuedHanzi: []string{"很", "快"},
	}, nil
}

func (m *mockAPIStore) GetUserSettings(_ context.Context, userID string) (domain.UserSettings, error) {
	if m.settings.UserID == "" {
		m.settings = domain.UserSettings{
			UserID:                userID,
			DailyNewHanziLimit:    10,
			DailyNewVocabLimit:    15,
			DailyReviewLimit:      200,
			EnforceHanziFirstGate: true,
			HanziUnlockMinStab:    1.0,
			DesiredRetention:      0.90,
			ShowTraditional:       true,
		}
	}
	return m.settings, nil
}

func (m *mockAPIStore) UpdateUserSettings(_ context.Context, _ string, cfg domain.UserSettings) error {
	m.settings = cfg
	return nil
}

func (m *mockAPIStore) GetDashboardStats(ctx context.Context, userID string) (supabase.DashboardStats, error) {
	cfg, _ := m.GetUserSettings(ctx, userID)
	return supabase.DashboardStats{
		HanziNew:         3,
		VocabNewEligible: 2,
		VocabNewGated:    4,
		ReviewedToday:    5,
		StreakDays:       2,
		TotalHanziCards:  10,
		HanziReadyTotal:  4,
		Settings:         cfg,
		HSK: []supabase.HSKLevelProgress{
			{Level: 1, Label: "HSK 1", TotalHanzi: 150, UnlockedHanzi: 10, ReadyHanzi: 4, TotalVocab: 301, UnlockedVocab: 5},
		},
	}, nil
}

func (m *mockAPIStore) GetNextStudyCard(_ context.Context, _ string, _ string, _ *dictionary.Engine) (*supabase.StudyCard, error) {
	return m.studyCard, nil
}

func (m *mockAPIStore) SubmitCardReview(_ context.Context, userID, cardID string, rating srs.Rating, durationMs int32) (domain.Card, error) {
	m.reviewCalls++
	m.studyCard = nil
	return domain.Card{
		ID:           cardID,
		UserID:       userID,
		SubjectType:  domain.CardSubjectHanzi,
		HanziLiteral: "发",
		State:        domain.FSRSStateLearning,
		Reps:         1,
		Stability:    3.173,
	}, nil
}

func (m *mockAPIStore) UnlockHSKBatch(_ context.Context, _ string, _ int16, target string, _ int) (int, int, error) {
	if target == "hanzi" {
		return 10, 0, nil
	}
	return 4, 10, nil
}

func (m *mockAPIStore) ListUserCards(_ context.Context, _ string, _ string, _ string, _ int) ([]supabase.CollectionItem, error) {
	return []supabase.CollectionItem{
		{
			CardID:         "c-1",
			SubjectType:    domain.CardSubjectHanzi,
			Facet:          domain.FacetMeaning,
			DisplayText:    "发",
			Pinyin:         "fā",
			MeaningPreview: "send out",
			State:          domain.FSRSStateNew,
			DueAt:          time.Now(),
		},
	}, nil
}

func (m *mockAPIStore) DeleteCard(_ context.Context, _ string, _ string) (string, error) {
	return "发", nil
}

func (m *mockAPIStore) LoadConfusablesMap(_ context.Context, _ string) (map[string][]dictionary.ConfusableHint, error) {
	return map[string][]dictionary.ConfusableHint{
		"发": {{Literal: "友", Pinyin: "yǒu", Meaning: "friend", Radical: "又", Kind: "visual", NotePT: "Ambos têm 又 na base"}},
	}, nil
}

func (m *mockAPIStore) GetConfusablesForHanzi(_ context.Context, _, literal string) ([]dictionary.ConfusableHint, error) {
	if literal == "发" {
		return []dictionary.ConfusableHint{
			{Literal: "友", Pinyin: "yǒu", Meaning: "friend", Radical: "又", Kind: "visual", NotePT: "Ambos têm 又 na base"},
		}, nil
	}
	return nil, nil
}

func (m *mockAPIStore) ListGameSentences(_ context.Context, _ *dictionary.UserKnownSnapshot, _ int) ([]supabase.ExampleSentence, error) {
	return []supabase.ExampleSentence{
		{
			TatoebaID:     1,
			ChineseText:   "我很喜欢学习中文。",
			PinyinText:    "Wǒ hěn xǐhuan xuéxí Zhōngwén.",
			TranslationPT: "Eu gosto muito de estudar chinês.",
			KnownPercent:  90,
		},
	}, nil
}

func (m *mockAPIStore) AddUserConfusable(_ context.Context, _, _, _, _ string) error {
	return nil
}

func (m *mockAPIStore) FindIPlusOneSentences(_ context.Context, targetText string, _ *dictionary.UserKnownSnapshot, _ int) ([]supabase.ExampleSentence, error) {
	return []supabase.ExampleSentence{
		{
			TatoebaID:     101,
			ChineseText:   targetText + "很快。",
			PinyinText:    "fāzhǎn hěn kuài.",
			TranslationPT: "Desenvolve-se muito rápido.",
			KnownPercent:  100,
			IsIPlusOne:    true,
		},
	}, nil
}

func (m *mockAPIStore) ListRadicals(_ context.Context, _, _ string, _ int) ([]supabase.RadicalSummary, error) {
	return []supabase.RadicalSummary{
		{
			Radical:       "水",
			KangxiNumber:  85,
			Variants:      []string{"氵"},
			StrokeCount:   4,
			Pinyin:        "shuǐ",
			NamePT:        "Água",
			MeaningPT:     "água, rio, líquido",
			TotalHanzi:    420,
			HSKHanzi:      160,
			UnlockedHanzi: 3,
		},
	}, nil
}

func (m *mockAPIStore) GetRadicalDetail(_ context.Context, _, radicalChar string) (supabase.RadicalDetail, error) {
	return supabase.RadicalDetail{
		Summary: supabase.RadicalSummary{
			Radical:      radicalChar,
			KangxiNumber: 85,
			Variants:     []string{"氵"},
			StrokeCount:  4,
			Pinyin:       "shuǐ",
			NamePT:       "Água",
			MeaningPT:    "água, rio, líquido",
		},
		HanziList: []supabase.RadicalHanziItem{
			{Literal: "水", Pinyin: "shuǐ", Meaning: "water", StrokeCount: 4, HSKLevelMin: 1, CardStatus: "new"},
		},
	}, nil
}

func (m *mockAPIStore) UnlockRadicalHanzi(_ context.Context, _, _ string, _ int) (int, error) {
	return 5, nil
}

func newTestServer(t *testing.T) (*Server, *mockAPIStore, string) {
	t.Helper()

	hanzi := []domain.Hanzi{
		{Literal: "发", PinyinReadings: []string{"fā"}, MeaningsEN: []string{"send out"}, Radical: "又", StrokeCount: 5, HSKLevelMin: 3},
		{Literal: "展", PinyinReadings: []string{"zhǎn"}, MeaningsEN: []string{"expand"}, Radical: "尸", StrokeCount: 10, HSKLevelMin: 3},
		{Literal: "很", PinyinReadings: []string{"hěn"}, MeaningsEN: []string{"very"}, Radical: "彳", StrokeCount: 9, HSKLevelMin: 1},
		{Literal: "快", PinyinReadings: []string{"kuài"}, MeaningsEN: []string{"fast"}, Radical: "忄", StrokeCount: 7, HSKLevelMin: 1},
	}
	vocabs := []domain.VocabItem{
		{ID: "v-fazhan", Simplified: "发展", Traditional: "發展", Pinyin: "fāzhǎn", PinyinNumbered: "fa1 zhan3", PoSTags: []string{"动"}, MeaningsEN: []string{"development", "to develop"}, HSKLevelMin: 3, AudioStorageKey: "cmn/cmn-发展.mp3"},
	}
	cedict := []domain.CedictEntry{
		{Simplified: "很快", Traditional: "很快", PinyinNumbered: "hen3 kuai4", PinyinMarks: "hěn kuài", Definitions: []string{"very fast"}},
	}

	engine := dictionary.NewEngine(hanzi, vocabs, cedict)
	store := &mockAPIStore{
		known: &dictionary.UserKnownSnapshot{
			Hanzi:                 map[string]dictionary.CardSummary{},
			VocabBySimplified:     map[string]dictionary.CardSummary{},
			VocabByID:             map[string]dictionary.CardSummary{},
			EnforceHanziFirstGate: true,
			HanziUnlockMinStab:    1.0,
		},
		hanziDetails: map[string]supabase.HanziDetail{
			"发": {
				Literal:      "发",
				StrokeCount:  5,
				StrokesSVG:   json.RawMessage(`{"strokes":["M0 0"],"medians":[]}`),
				CardStatus:   "none",
				RelatedWords: []supabase.RelatedWord{{VocabID: "v-fazhan", Simplified: "发展", Pinyin: "fāzhǎn"}},
			},
		},
	}

	mediaDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mediaDir, "cmn"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "cmn", "cmn-发展.mp3"), []byte("FAKE-MP3"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(engine, store, "local_single_user", mediaDir, "", "")
	srv.SetSyncController(&mockSyncController{
		status: localdb.SyncStatus{Mode: "local_first", Online: false, State: "offline", Pending: 2},
	})
	store.studyCard = &supabase.StudyCard{
		Card: domain.Card{
			ID:           "c-study-1",
			UserID:       "user-1",
			SubjectType:  domain.CardSubjectHanzi,
			HanziLiteral: "发",
			Facet:        domain.FacetMeaning,
			State:        domain.FSRSStateNew,
		},
		Hanzi: &supabase.HanziDetail{
			Literal:        "发",
			PinyinReadings: []string{"fā"},
			MeaningsEN:     []string{"send out"},
			Radical:        "又",
			StrokeCount:    5,
			HSKLevelMin:    3,
			StrokesSVG:     json.RawMessage(`{"strokes":["M 0 0 L 10 10"]}`),
		},
		Previews: srs.NewScheduler(nil, 0.9).PreviewRatings(domain.Card{State: domain.FSRSStateNew}, time.Now()),
	}
	return srv, store, mediaDir
}

func TestAPIRoutesAndCacheInvalidation(t *testing.T) {
	srv, store, _ := newTestServer(t)
	handler := withLocalAuth("user-1", srv.Routes())

	// 1. Health
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// 2. Analyze 3 layers
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/analyze", bytes.NewBufferString(`{"text":"发展很快","cursor":1}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("analyze status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var analyzeRes dictionary.AnalyzeResult
	if err := json.Unmarshal(rec.Body.Bytes(), &analyzeRes); err != nil {
		t.Fatalf("unmarshal analyze: %v", err)
	}
	if analyzeRes.ActiveToken == nil || analyzeRes.ActiveToken.Text != "发展" || analyzeRes.HoveredChar != "展" {
		t.Fatalf("unexpected analyze result: %+v", analyzeRes)
	}
	if analyzeRes.ActiveToken.Hanzi[1].CardStatus != "none" {
		t.Fatalf("expected initial 展 status none, got %q", analyzeRes.ActiveToken.Hanzi[1].CardStatus)
	}

	// 3. Segment, SegmentBatch, Lookup & Examples
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/dictionary/segment", bytes.NewBufferString(`{"text":"发展很快"}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("segment status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/dictionary/segment-batch", bytes.NewBufferString(`{"texts":["发展很快","发展"]}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"results"`) {
		t.Fatalf("segment-batch failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/examples?text=发展", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Desenvolve-se muito rápido.") {
		t.Fatalf("examples failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dictionary/lookup?text=发展", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("lookup status = %d", rec.Code)
	}

	// 4. Hanzi detail
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/hanzi/发", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("hanzi detail status = %d", rec.Code)
	}

	// 5. Mine Hanzi invalidates known cache
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards/mine-hanzi", bytes.NewBufferString(`{"literal":"展"}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mine-hanzi status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/analyze", bytes.NewBufferString(`{"text":"发展很快","cursor":1}`))
	handler.ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &analyzeRes); err != nil {
		t.Fatal(err)
	}
	if analyzeRes.ActiveToken.Hanzi[1].CardStatus != "new" {
		t.Fatalf("expected 展 CardStatus=new after mine-hanzi cache invalidation, got %q", analyzeRes.ActiveToken.Hanzi[1].CardStatus)
	}

	// 6. Mine Vocab
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cards/mine-vocab", bytes.NewBufferString(`{"simplified":"很快","sentence_text":"发展很快"}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mine-vocab status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// 7. Known map
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/user/known-map", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || store.loadKnownCalls < 2 {
		t.Fatalf("known-map status=%d loadKnownCalls=%d", rec.Code, store.loadKnownCalls)
	}

	// 8. CORS preflight for Brave extension
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/analyze", nil)
	req.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "chrome-extension://abcdefghijklmnop" {
		t.Fatalf("CORS preflight failed: code=%d allow=%q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 9. Local-first audio serving & path traversal protection
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/media/cmn/cmn-发展.mp3", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("media status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/media/cmn/..%2F..%2F.env", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on encoded traversal attempt, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/media/../.env", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("unexpected 200 on raw traversal attempt")
	}
}

func TestWebSRSAndStaticRoutes(t *testing.T) {
	srv, store, _ := newTestServer(t)
	handler := withLocalAuth("user-1", srv.Routes())

	// 1. Dashboard
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Mandarim Lab") || !strings.Contains(rec.Body.String(), "HSK 1") {
		t.Fatalf("dashboard failed: code=%d", rec.Code)
	}

	// 2. Study page + Submit review
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/study", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "study-stage") || !strings.Contains(rec.Body.String(), "发") {
		t.Fatalf("study page failed: code=%d", rec.Code)
	}

	form := url.Values{"rating": {"3"}, "mode": {"all"}, "duration_ms": {"950"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/study/cards/c-study-1/review", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || store.reviewCalls != 1 || !strings.Contains(rec.Body.String(), "Fila do dia concluída!") {
		t.Fatalf("review submit failed: code=%d calls=%d body=%s", rec.Code, store.reviewCalls, rec.Body.String())
	}

	// 3. Collection & Settings
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/collection", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "发") {
		t.Fatalf("collection page failed: code=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/settings", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "enforce_hanzi_first_gate") {
		t.Fatalf("settings page failed: code=%d", rec.Code)
	}

	// 3b. Radicals Atlas & Detail & Confusable log
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/radicals", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Atlas dos 214 Radicais") || !strings.Contains(rec.Body.String(), "Água") {
		t.Fatalf("radicals page failed: code=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/radicals/detail?r="+url.QueryEscape("水"), nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Kangxi #85") {
		t.Fatalf("radical detail failed: code=%d", rec.Code)
	}

	confForm := url.Values{"hanzi_a": {"发"}, "hanzi_b": {"友"}, "note_pt": {"Base igual"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/study/cards/c-study-1/confuse", strings.NewReader(confForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Alerta salvo") {
		t.Fatalf("confusable post failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4. Embedded static assets (CSS, local HTMX, Study JS) & unified PWA redirect
	for _, asset := range []string{"/static/css/app.css", "/static/js/htmx.min.js", "/static/js/study.js"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, asset, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("static asset %s failed: code=%d len=%d", asset, rec.Code, rec.Body.Len())
		}
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/mobile", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/pwa/" {
		t.Fatalf("expected GET /mobile -> 302 /pwa/, got code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/web/sync-badge", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Offline") {
		t.Fatalf("sync-badge failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sync/status", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pending":2`) {
		t.Fatalf("sync/status failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. GitHub Pages standalone PWA preview (/pwa/)
	for _, pwaPath := range []string{
		"/pwa/",
		"/pwa/config.js",
		"/pwa/manifest.webmanifest",
		"/pwa/sw.js",
		"/pwa/js/config.js",
		"/pwa/js/idb.js",
		"/pwa/js/fsrs.js",
		"/pwa/js/supabase.js",
		"/pwa/js/app.js",
		"/pwa/wasm/fsrs.wasm",
	} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, pwaPath, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("pwa preview %s failed: code=%d len=%d", pwaPath, rec.Code, rec.Body.Len())
		}
		if strings.HasSuffix(pwaPath, ".wasm") && rec.Header().Get("Content-Type") != "application/wasm" {
			t.Fatalf("expected application/wasm for %s, got %q", pwaPath, rec.Header().Get("Content-Type"))
		}
	}

	// 6. Settings PWA setup hash & Media fallback safe CJK storage key redirect
	t.Setenv("SUPABASE_ANON_KEY", "test-anon-key")
	remoteSrv := NewServer(srv.engine, store, "local_single_user", t.TempDir(), "https://demo.supabase.co", "mandarim-audio")
	remoteHandler := withLocalAuth("user-1", remoteSrv.Routes())

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/settings", nil)
	remoteHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "settings-form-wrap") || !strings.Contains(rec.Body.String(), "#setup=") {
		t.Fatalf("settings page missing form or setup hash: code=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/media/cmn/cmn-一些.mp3", nil)
	remoteHandler.ServeHTTP(rec, req)
	wantRedirect := "https://demo.supabase.co/storage/v1/object/public/mandarim-audio/" + domain.SafeAudioStorageKey("cmn/cmn-一些.mp3")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != wantRedirect {
		t.Fatalf("media fallback redirect = (%d, %q), want (302, %q)", rec.Code, rec.Header().Get("Location"), wantRedirect)
	}

	// 7. Pluggable translator API endpoints
	trMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "translator_model": "opus-mt-zh-en"})
		case "/translate":
			_ = json.NewEncoder(w).Encode(map[string]string{"target_text": "Rapid development", "model": "opus-mt-zh-en"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer trMock.Close()

	srv.SetTranslator(translator.NewRouter(translator.Config{
		DefaultProvider: translator.ProviderLocalCT2,
		LocalURL:        trMock.URL,
		CacheSize:       16,
	}))

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/translate/status", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"opus-mt-zh-en"`) {
		t.Fatalf("translate/status failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/translate", bytes.NewBufferString(`{"text":"发展很快","from_lang":"zh","to_lang":"en"}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Rapid development"`) {
		t.Fatalf("translate failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 8. External Game HUD configuration & hotkey editor (/game-hud)
	t.Setenv("MLAB_HUD_CONFIG_PATH", filepath.Join(t.TempDir(), "hud_cfg.json"))
	t.Setenv("MLAB_PROFILES_PATH", filepath.Join(t.TempDir(), "profiles.json"))

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/game-hud", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "game-hud-config-wrap") || !strings.Contains(rec.Body.String(), "Alt+Shift+C") || !strings.Contains(rec.Body.String(), `value="["`) {
		t.Fatalf("GET /game-hud failed: code=%d", rec.Code)
	}

	hudForm := url.Values{
		"blur_px":               {"18"},
		"bg_opacity":            {"0.30"},
		"cover_opacity":         {"0.90"},
		"font_size_zh":          {"28"},
		"font_size_tr":          {"16"},
		"click_through_default": {"on"},
		"hk_capture":            {"Ctrl+Alt+C"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/game-hud", strings.NewReader(hudForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Ctrl+Alt+C") {
		t.Fatalf("POST /game-hud failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	profForm := url.Values{
		"game_id":        {"endfield"},
		"overlay_mode":   {"above"},
		"xray_mode":      {"grammar"},
		"direction":      {"zh:en"},
		"no_overlay":     {"on"},
		"set_as_default": {"on"},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/game-hud/profile", strings.NewReader(profForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "endfield") || !strings.Contains(rec.Body.String(), "Padrão") {
		t.Fatalf("POST /game-hud/profile failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/game-hud/profile/delete", strings.NewReader(url.Values{"game_id": {"endfield"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "removido") {
		t.Fatalf("POST /game-hud/profile/delete failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 9. Pleco Desktop Dictionary (/dictionary, /dictionary/entry, /api/v1/dictionary/search) & Active Games (/games, /api/v1/games/session)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/dictionary?q=%E5%8F%91", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dict-results") {
		t.Fatalf("GET /dictionary failed: code=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/dictionary/entry?q=%E5%8F%91%E5%B1%95", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data-writing-pad") || !strings.Contains(rec.Body.String(), "发") {
		t.Fatalf("GET /dictionary/entry failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/dictionary/search?q=fa", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hits"`) {
		t.Fatalf("GET /api/v1/dictionary/search failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/games", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data-games-root") {
		t.Fatalf("GET /games failed: code=%d", rec.Code)
	}

	for _, gm := range []string{"sentence_builder", "audio_confusables", "radical_sprint"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/api/v1/games/session?mode="+gm, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"questions"`) {
			t.Fatalf("GET /api/v1/games/session?mode=%s failed: code=%d body=%s", gm, rec.Code, rec.Body.String())
		}
	}
}

type mockOCRClient struct {
	res gametranslator.OCRResult
	err error
}

func (m *mockOCRClient) Recognize(_ context.Context, _ []byte) (gametranslator.OCRResult, error) {
	return m.res, m.err
}

func (m *mockOCRClient) Health(_ context.Context) (bool, string) {
	return m.err == nil, "mock"
}

func TestOCRAnalyzeAndGameHUDPreset(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("MLAB_HUD_CONFIG_PATH", filepath.Join(tmpDir, "game_hud_config.json"))
	t.Setenv("MLAB_PROFILES_PATH", filepath.Join(tmpDir, "game_profiles.json"))

	eng := dictionary.NewEngine(
		[]domain.Hanzi{
			{Literal: "学", PinyinReadings: []string{"xué"}, MeaningsEN: []string{"study"}},
			{Literal: "习", PinyinReadings: []string{"xí"}, MeaningsEN: []string{"practice"}},
			{Literal: "中", PinyinReadings: []string{"zhōng"}, MeaningsEN: []string{"middle"}},
			{Literal: "文", PinyinReadings: []string{"wén"}, MeaningsEN: []string{"language"}},
		},
		[]domain.VocabItem{
			{Simplified: "学习", Traditional: "學習", Pinyin: "xué xí", MeaningsEN: []string{"to study"}, PoSTags: []string{"v"}},
			{Simplified: "中文", Traditional: "中文", Pinyin: "zhōng wén", MeaningsEN: []string{"Chinese language"}, PoSTags: []string{"n"}},
		},
		nil,
	)

	store := &mockAPIStore{
		known: &dictionary.UserKnownSnapshot{
			Hanzi: make(map[string]dictionary.CardSummary),
			VocabBySimplified: make(map[string]dictionary.CardSummary),
		},
	}

	srv := NewServer(eng, store, "local_single_user", tmpDir, "", "mandarim-audio")
	srv.SetOCR(&mockOCRClient{
		res: gametranslator.OCRResult{
			Text:        "FPS 120 学习中文",
			ImageWidth:  1000,
			ImageHeight: 500,
			Confidence:  0.94,
			Blocks: []gametranslator.OCRBlock{
				{Text: "FPS 120", X: 10, Y: 10, W: 80, H: 30, Confidence: 0.99},
				{Text: "学习中文", X: 200, Y: 400, W: 600, H: 60, Confidence: 0.96},
			},
		},
	})
	handler := withLocalAuth("user-1", srv.Routes())

	// 1x1 transparent PNG base64
	tinyPNGDataURL := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ocr/analyze", bytes.NewBufferString(`{"image_data_url":"`+tinyPNGDataURL+`"}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/ocr/analyze expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var ocrResp struct {
		Text   string `json:"text"`
		Blocks []struct {
			Text     string                   `json:"text"`
			NX       float64                  `json:"nx"`
			NY       float64                  `json:"ny"`
			NW       float64                  `json:"nw"`
			NH       float64                  `json:"nh"`
			Analysis dictionary.AnalyzeResult `json:"analysis"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ocrResp); err != nil {
		t.Fatalf("decode /api/v1/ocr/analyze response: %v", err)
	}
	if len(ocrResp.Blocks) != 1 || ocrResp.Blocks[0].Text != "学习中文" {
		t.Fatalf("expected 1 filtered CJK block '学习中文', got %+v", ocrResp.Blocks)
	}
	if ocrResp.Blocks[0].NX != 0.2 || ocrResp.Blocks[0].NY != 0.8 || ocrResp.Blocks[0].NW != 0.6 {
		t.Fatalf("unexpected normalized coords: %+v", ocrResp.Blocks[0])
	}
	if len(ocrResp.Blocks[0].Analysis.Tokens) != 2 {
		t.Fatalf("expected 2 segmented tokens ('学习', '中文'), got %+v", ocrResp.Blocks[0].Analysis.Tokens)
	}

	// Missing image_data_url returns 400
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/ocr/analyze", bytes.NewBufferString(`{}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing image_data_url, got %d", rec.Code)
	}

	// Preset POST /game-hud/preset (minecraft) saves profile and activates as default
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/game-hud/preset", strings.NewReader(url.Values{"preset": {"minecraft"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "minecraft") || !strings.Contains(rec.Body.String(), "Padrão") {
		t.Fatalf("POST /game-hud/preset failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	profStore, err := gametranslator.OpenProfileStore(filepath.Join(tmpDir, "game_profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	mc := profStore.Get("minecraft")
	if mc.OverlayMode != gametranslator.OverlayModeInPlace || !mc.AutoCapture || mc.EnableEvdev == nil || !*mc.EnableEvdev {
		t.Fatalf("unexpected persisted minecraft preset: %+v", mc)
	}
}
