package gametranslator

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/translator"
)

type mockCapturer struct {
	png []byte
	reg Region
}

func (m mockCapturer) CaptureRegion(context.Context, Region) ([]byte, error) { return m.png, nil }
func (m mockCapturer) CaptureFullScreen(context.Context) ([]byte, error)     { return m.png, nil }
func (m mockCapturer) SelectRegion(context.Context) (Region, error)          { return m.reg, nil }

type mockOCR struct {
	res OCRResult
}

func (m mockOCR) Recognize(context.Context, []byte) (OCRResult, error) { return m.res, nil }
func (m mockOCR) Health(context.Context) (bool, string)                { return true, "mock-ocr" }

func TestHubOfflineSubtitleTranslateAndMining(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st, err := localdb.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("localdb.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	userID := "11111111-1111-4111-8111-111111111111"
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO hanzi (literal, traditional, pinyin_readings, meanings_en, radical, stroke_count, hsk_level_min) VALUES ('发','發','["fā"]','["send"]','又',5,3)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO hanzi (literal, traditional, pinyin_readings, meanings_en, radical, stroke_count, hsk_level_min) VALUES ('展','展','["zhǎn"]','["expand"]','尸',10,3)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO vocab_items (id, simplified, traditional, pinyin, pinyin_numbered, pos_tags, meanings_en, hsk_level_min) VALUES ('v-fz','发展','發展','fāzhǎn','fa1 zhan3','["动"]','["to develop"]',3)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO vocab_hanzi_map (vocab_id, hanzi_char, position) VALUES ('v-fz','发',0),('v-fz','展',1)`); err != nil {
		t.Fatal(err)
	}

	hList, vList, cList, err := st.LoadEngineData(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	engine := dictionary.NewEngine(hList, vList, cList)

	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "translator_model": "opus-mt-zh-en"})
		case "/translate":
			_ = json.NewEncoder(w).Encode(map[string]string{"target_text": "Develop quickly", "model": "opus-mt-zh-en"})
		}
	}))
	defer trSrv.Close()

	router := translator.NewRouter(translator.Config{
		DefaultProvider: translator.ProviderLocalCT2,
		LocalURL:        trSrv.URL,
		CacheSize:       32,
	})
	ps, err := OpenProfileStore(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	mediaDir := filepath.Join(t.TempDir(), "media")

	hub, err := NewHub(HubConfig{
		Store:        st,
		UserID:       userID,
		Engine:       engine,
		Translator:   router,
		Capturer:     mockCapturer{png: []byte("FAKEPNG"), reg: Region{X: 10, Y: 20, W: 300, H: 80}},
		OCR:          mockOCR{res: OCRResult{Text: "发展"}},
		ProfileStore: ps,
		Initial:      DefaultGameProfile("endfield"),
		MediaDir:     mediaDir,
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	handler := hub.Routes()

	// 1. UI HTML/JS + External /control panel served
	for _, path := range []string{"/overlay/", "/overlay/overlay.css", "/overlay/overlay.js", "/control"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("GET %s failed: %d", path, rec.Code)
		}
	}

	// 2. Capture full screen + Select region + Capture via DispatchAction stores lastCapturePNG & pushes to history
	if res, err := hub.DispatchAction(ctx, "capture-full"); err != nil || !strings.Contains(res.Message, "发展") {
		t.Fatalf("DispatchAction capture-full failed: res=%+v err=%v", res, err)
	}
	if res, err := hub.DispatchAction(ctx, "select-region"); err != nil || !res.Profile.Region.IsValid() {
		t.Fatalf("DispatchAction select-region failed: res=%+v err=%v", res, err)
	}
	if res, err := hub.DispatchAction(ctx, "capture"); err != nil || !strings.Contains(res.Message, "发展") {
		t.Fatalf("DispatchAction capture failed: res=%+v err=%v", res, err)
	}

	// 3. External/hook subtitle injection appends 2nd line to history
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/subtitle", bytes.NewBufferString(`{"text":"发。","source":"external"}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Develop quickly"`) {
		t.Fatalf("POST /api/subtitle unexpected: %d body=%s", rec.Code, rec.Body.String())
	}

	// 4. History navigation & keyboard word selection + mining with screenshot thumbnail
	if res, err := hub.DispatchAction(ctx, "prev-line"); err != nil || res.HUDUI.HistoryIndex != 0 {
		t.Fatalf("prev-line unexpected: res=%+v err=%v", res, err)
	}
	if res, err := hub.DispatchAction(ctx, "next-word"); err != nil || res.HUDUI.SelectedTokenIdx != 0 {
		t.Fatalf("next-word unexpected: res=%+v err=%v", res, err)
	}
	mineRes, err := hub.DispatchAction(ctx, "mine-word")
	if err != nil || mineRes.CapturePath == "" {
		t.Fatalf("mine-word failed or missing capture thumb: res=%+v err=%v", mineRes, err)
	}
	if _, statErr := os.Stat(mineRes.CapturePath); statErr != nil {
		t.Fatalf("expected capture thumbnail on disk at %s: %v", mineRes.CapturePath, statErr)
	}

	// 5. Passive/interactive + visible toggles via POST /api/action
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/action", bytes.NewBufferString(`{"action":"toggle-interactive"}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"interactive":true`) {
		t.Fatalf("POST /api/action toggle-interactive unexpected: %d body=%s", rec.Code, rec.Body.String())
	}

	if res, err := hub.DispatchAction(ctx, "toggle-visible"); err != nil || res.HUDUI.Visible {
		t.Fatalf("toggle-visible expected visible=false, got res=%+v err=%v", res, err)
	}
	if res, err := hub.DispatchAction(ctx, "toggle-visible"); err != nil || !res.HUDUI.Visible {
		t.Fatalf("toggle-visible expected visible=true, got res=%+v err=%v", res, err)
	}

	if res, err := hub.DispatchAction(ctx, "mine-hanzi"); err != nil || !strings.Contains(res.Message, "发") {
		t.Fatalf("mine-hanzi unexpected: res=%+v err=%v", res, err)
	}

	var srcType, srcTitle string
	if err := st.DB().QueryRowContext(ctx, `SELECT source_type, source_title FROM sentences LIMIT 1`).Scan(&srcType, &srcTitle); err != nil {
		t.Fatal(err)
	}
	if srcType != string(domain.SourceGameOCR) || srcTitle != "Jogo: endfield" {
		t.Fatalf("unexpected mined sentence source: type=%q title=%q", srcType, srcTitle)
	}

	pend, err := st.PendingSyncCount(ctx)
	if err != nil || pend < 3 {
		t.Fatalf("expected outbox >= 3 after offline mining, got %d (err=%v)", pend, err)
	}
}

func TestHubFullscreenARBlocksFilteringNavigationAndMining(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st, err := localdb.Open(ctx, filepath.Join(t.TempDir(), "ar_test.db"))
	if err != nil {
		t.Fatalf("localdb.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	userID := "22222222-2222-4222-8222-222222222222"
	for _, q := range []string{
		`INSERT INTO hanzi (literal, traditional, pinyin_readings, meanings_en, radical, stroke_count, hsk_level_min) VALUES ('探','探','["tàn"]','["explore"]','扌',11,4)`,
		`INSERT INTO hanzi (literal, traditional, pinyin_readings, meanings_en, radical, stroke_count, hsk_level_min) VALUES ('索','索','["suǒ"]','["search"]','糸',10,4)`,
		`INSERT INTO hanzi (literal, traditional, pinyin_readings, meanings_en, radical, stroke_count, hsk_level_min) VALUES ('找','找','["zhǎo"]','["find"]','扌',7,1)`,
		`INSERT INTO hanzi (literal, traditional, pinyin_readings, meanings_en, radical, stroke_count, hsk_level_min) VALUES ('到','到','["dào"]','["arrive"]','刂',8,1)`,
		`INSERT INTO vocab_items (id, simplified, traditional, pinyin, pinyin_numbered, pos_tags, meanings_en, hsk_level_min) VALUES ('v-ts','探索','探索','tànsuǒ','tan4 suo3','["动"]','["to explore"]',4)`,
		`INSERT INTO vocab_items (id, simplified, traditional, pinyin, pinyin_numbered, pos_tags, meanings_en, hsk_level_min) VALUES ('v-zd','找到','找到','zhǎodào','zhao3 dao4','["动"]','["to find"]',2)`,
		`INSERT INTO vocab_hanzi_map (vocab_id, hanzi_char, position) VALUES ('v-ts','探',0),('v-ts','索',1),('v-zd','找',0),('v-zd','到',1)`,
	} {
		if _, err := st.DB().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	hList, vList, cList, err := st.LoadEngineData(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	engine := dictionary.NewEngine(hList, vList, cList)

	trSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "translator_model": "opus-mt-zh-en"})
		case "/translate":
			var req struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			tr := "Translated: " + req.Text
			if req.Text == "探索" {
				tr = "Explore"
			} else if req.Text == "找到罗杰" {
				tr = "Find Roger"
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"target_text": tr, "model": "opus-mt-zh-en"})
		}
	}))
	defer trSrv.Close()

	router := translator.NewRouter(translator.Config{
		DefaultProvider: translator.ProviderLocalCT2,
		LocalURL:        trSrv.URL,
		CacheSize:       32,
	})
	ps, err := OpenProfileStore(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}

	ocrStub := mockOCR{res: OCRResult{
		Text:        "TAB 113ms 说 探索 找到罗杰",
		ImageWidth:  1920,
		ImageHeight: 1080,
		Blocks: []OCRBlock{
			{Text: "TAB", X: 10, Y: 10, W: 40, H: 20, Confidence: 0.99},
			{Text: "113ms", X: 60, Y: 10, W: 60, H: 20, Confidence: 0.99},
			{Text: "说", X: 140, Y: 10, W: 22, H: 22, Confidence: 0.40},
			{Text: "探索", X: 96, Y: 54, W: 192, H: 54, Confidence: 0.96},
			{Text: "找到罗杰", X: 192, Y: 270, W: 288, H: 54, Confidence: 0.97},
		},
	}}

	var quitCalled atomic.Bool
	hub, err := NewHub(HubConfig{
		Store:        st,
		UserID:       userID,
		Engine:       engine,
		Translator:   router,
		Capturer:     mockCapturer{png: []byte("FAKEPNG"), reg: Region{X: 2112, Y: 540, W: 960, H: 108}},
		OCR:          ocrStub,
		ProfileStore: ps,
		Initial:      DefaultGameProfile("endfield"),
		OnQuit:       func() { quitCalled.Store(true) },
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	handler := hub.Routes()

	// 1. Toggle visual mode cycles above -> cover -> inplace -> above
	for _, wantMode := range []string{OverlayModeCover, OverlayModeInPlace, OverlayModeAbove} {
		res, aerr := hub.DispatchAction(ctx, "toggle-mode")
		if aerr != nil || res.Profile.OverlayMode != wantMode {
			t.Fatalf("toggle-mode expected %q, got %q (err=%v)", wantMode, res.Profile.OverlayMode, aerr)
		}
	}

	// 2. Capture full filters English/low-conf noise and translates + normalizes Chinese blocks
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/capture-full", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/capture-full status %d: %s", rec.Code, rec.Body.String())
	}
	var ev SubtitleEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &ev); err != nil {
		t.Fatalf("decode capture-full response: %v", err)
	}
	if len(ev.Blocks) != 2 {
		t.Fatalf("expected 2 filtered Chinese blocks, got %d (%+v)", len(ev.Blocks), ev.Blocks)
	}
	if ev.Blocks[0].Text != "探索" || ev.Blocks[0].Translation == nil || ev.Blocks[0].Translation.TargetText != "Explore" {
		t.Fatalf("unexpected block 0: %+v", ev.Blocks[0])
	}
	if math.Abs(ev.Blocks[0].NX-0.05) > 1e-6 || math.Abs(ev.Blocks[0].NY-0.05) > 1e-6 || math.Abs(ev.Blocks[0].NW-0.10) > 1e-6 || math.Abs(ev.Blocks[0].NH-0.05) > 1e-6 {
		t.Fatalf("unexpected block 0 normalized coords: %+v", ev.Blocks[0])
	}
	if ev.Blocks[1].Text != "找到罗杰" || ev.Blocks[1].Translation == nil || ev.Blocks[1].Translation.TargetText != "Find Roger" {
		t.Fatalf("unexpected block 1: %+v", ev.Blocks[1])
	}

	// 3. Step selection into block 2 ("找到罗杰") and mine word -> saves ONLY block 2's clean sentence
	if _, err := hub.DispatchAction(ctx, "next-word"); err != nil {
		t.Fatalf("first next-word failed: %v", err)
	}
	res2, err := hub.DispatchAction(ctx, "next-word")
	if err != nil || res2.Message != "Selecionado: 找到" {
		t.Fatalf("second next-word expected Encontrado/找到, got res=%+v err=%v", res2, err)
	}
	if _, err := hub.DispatchAction(ctx, "mine-word"); err != nil {
		t.Fatalf("mine-word failed: %v", err)
	}

	var minedSentence string
	if err := st.DB().QueryRowContext(ctx, `SELECT chinese_text FROM sentences ORDER BY rowid DESC LIMIT 1`).Scan(&minedSentence); err != nil {
		t.Fatal(err)
	}
	if minedSentence != "找到罗杰" {
		t.Fatalf("expected clean block sentence 找到罗杰, got %q", minedSentence)
	}

	// 4. Region capture with monitor geometry maps block coords into active monitor [0..1] space
	uiRec := httptest.NewRecorder()
	uiReq := httptest.NewRequest(http.MethodPost, "/api/ui-state", bytes.NewBufferString(`{"monitor":{"x":1920,"y":0,"w":1920,"h":1080}}`))
	handler.ServeHTTP(uiRec, uiReq)
	if uiRec.Code != http.StatusOK {
		t.Fatalf("POST /api/ui-state monitor failed: %d", uiRec.Code)
	}
	if _, err := hub.DispatchAction(ctx, "select-region"); err != nil {
		t.Fatalf("select-region failed: %v", err)
	}
	capRec := httptest.NewRecorder()
	handler.ServeHTTP(capRec, httptest.NewRequest(http.MethodPost, "/api/capture", nil))
	if capRec.Code != http.StatusOK {
		t.Fatalf("POST /api/capture failed: %d", capRec.Code)
	}
	var regEv SubtitleEvent
	if err := json.Unmarshal(capRec.Body.Bytes(), &regEv); err != nil {
		t.Fatal(err)
	}
	// Block 0 in 1920-wide OCR space is at X=96/1920 = 0.05 of captureRegion(X=2112, W=960) -> absX = 2160 -> (2160-1920)/1920 = 0.125
	if len(regEv.Blocks) == 0 || math.Abs(regEv.Blocks[0].NX-0.125) > 1e-4 {
		t.Fatalf("expected region block NX ~ 0.125 in monitor space, got %+v", regEv.Blocks)
	}

	// 5. `quit` action schedules OnQuit cleanly
	if res, err := hub.DispatchAction(ctx, "quit"); err != nil || !res.OK {
		t.Fatalf("quit action failed: res=%+v err=%v", res, err)
	}
	deadline := time.Now().Add(time.Second)
	for !quitCalled.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !quitCalled.Load() {
		t.Fatalf("expected OnQuit callback to fire after DispatchAction(quit)")
	}
}

func TestPresetsAndClearAction(t *testing.T) {
	if got := NormalizeAction("clear"); got != "clear" {
		t.Fatalf("expected NormalizeAction(clear) == clear, got %q", got)
	}
	if got := NormalizeAction("clear-overlay"); got != "clear" {
		t.Fatalf("expected NormalizeAction(clear-overlay) == clear, got %q", got)
	}

	mc, ok := PresetProfile("minecraft")
	if !ok {
		t.Fatalf("expected PresetProfile(minecraft) to exist")
	}
	if mc.OverlayMode != OverlayModeInPlace || !mc.AutoCapture {
		t.Fatalf("unexpected minecraft overlay/auto: %+v", mc)
	}
	if mc.EnableEvdev == nil || !*mc.EnableEvdev || mc.WatchClipboard == nil || !*mc.WatchClipboard {
		t.Fatalf("expected minecraft preset to enable evdev & clipboard: %+v", mc)
	}

	safe, ok := PresetProfile("safe-online")
	if !ok {
		t.Fatalf("expected PresetProfile(safe-online) to exist")
	}
	if safe.EnableEvdev == nil || *safe.EnableEvdev || safe.AutoCapture {
		t.Fatalf("expected safe-online preset to disable evdev & auto_capture: %+v", safe)
	}
	if _, ok := PresetProfile("unknown-xyz"); ok {
		t.Fatalf("expected unknown preset to return false")
	}

	ctx := context.Background()
	tmpDir := t.TempDir()
	st, err := localdb.Open(ctx, filepath.Join(tmpDir, "clear.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	eng := dictionary.NewEngine(
		[]domain.Hanzi{{Literal: "学", PinyinReadings: []string{"xué"}, MeaningsEN: []string{"study"}}},
		[]domain.VocabItem{{Simplified: "学习", Traditional: "學習", Pinyin: "xué xí", MeaningsEN: []string{"to study"}, PoSTags: []string{"v"}}},
		nil,
	)

	hub, err := NewHub(HubConfig{
		Store:   st,
		UserID:  "u1",
		Engine:  eng,
		Initial: mc,
	})
	if err != nil {
		t.Fatal(err)
	}

	handler := hub.Routes()
	subRec := httptest.NewRecorder()
	subReq := httptest.NewRequest(http.MethodPost, "/api/subtitle", bytes.NewBufferString(`{"text":"学习","source":"ocr"}`))
	handler.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK {
		t.Fatalf("POST /api/subtitle failed: %d %s", subRec.Code, subRec.Body.String())
	}
	if hub.latest == nil {
		t.Fatalf("expected hub.latest to be non-nil before clear")
	}

	res, err := hub.DispatchAction(ctx, "clear")
	if err != nil {
		t.Fatalf("DispatchAction(clear) failed: %v", err)
	}
	if !res.OK || res.Message != "Tela limpa" {
		t.Fatalf("unexpected clear action result: %+v", res)
	}
	if hub.latest != nil {
		t.Fatalf("expected hub.latest == nil after clear, got %+v", hub.latest)
	}
}

func TestHUDReusesUnchangedOCRBlocks(t *testing.T) {
	ctx := t.Context()
	store, err := localdb.Open(ctx, filepath.Join(t.TempDir(), "ocr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	var translated atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Text string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		translated.Add(1)
		if err := json.NewEncoder(w).Encode(map[string]string{"target_text": "translated " + req.Text}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	hub, err := NewHub(HubConfig{
		Store: store, Engine: dictionary.NewEngine(nil, nil, nil),
		Translator: translator.NewRouter(translator.Config{LocalURL: server.URL, CacheSize: 10}),
		Initial:    DefaultGameProfile("ocr-test"),
	})
	if err != nil {
		t.Fatal(err)
	}
	original := OCRResult{ImageWidth: 600, ImageHeight: 300, Blocks: []OCRBlock{
		{Text: "现在出发", W: 90, H: 24}, {Text: "去书店", Y: 40, W: 90, H: 24},
	}}
	frame := capturedFrame{full: true}
	event, err := hub.processOCRResult(ctx, original, "full_ocr", frame)
	if err != nil || event == nil || event.Translation == nil || translated.Load() != 2 {
		t.Fatalf("primeiro quadro: %+v, err=%v, traduções=%d", event, err, translated.Load())
	}
	moved := original
	moved.Blocks = append([]OCRBlock(nil), original.Blocks...)
	moved.Blocks[0].X = 25
	if equivalentOCR(original, moved) {
		t.Fatal("o movimento de uma caixa deve atualizar a posição do overlay")
	}
	moved.Blocks[1].Text = "去学校"
	event, err = hub.processOCRResult(ctx, moved, "full_ocr", frame)
	if err != nil || event == nil || event.Translation == nil || translated.Load() != 3 {
		t.Fatalf("segundo quadro: %+v, err=%v, traduções=%d", event, err, translated.Load())
	}
	if got := event.Translation.TargetText; got != "translated 现在出发\ntranslated 去学校" || event.Blocks[0].X != 25 {
		t.Fatalf("tradução/posição das caixas = %q %+v", got, event.Blocks)
	}
}

type reportingCapturer struct {
	mockCapturer
	sampled chan struct{}
}

func (c reportingCapturer) CaptureRegion(ctx context.Context, region Region) ([]byte, error) {
	select {
	case c.sampled <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return c.mockCapturer.CaptureRegion(ctx, region)
}

type waitingOCR struct {
	started chan struct{}
}

func (o waitingOCR) Recognize(ctx context.Context, _ []byte) (OCRResult, error) {
	close(o.started)
	<-ctx.Done()
	return OCRResult{}, ctx.Err()
}

func (waitingOCR) Health(context.Context) (bool, string) { return true, "" }

func TestHUDKeepsSamplingWhileOCRIsBusy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	store, err := localdb.Open(ctx, filepath.Join(t.TempDir(), "capture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 64, 32))); err != nil {
		t.Fatal(err)
	}
	sampled := make(chan struct{})
	ocr := waitingOCR{started: make(chan struct{})}
	profile := DefaultGameProfile("capture")
	profile.PollIntervalMs = 200
	profile.Region = Region{W: 64, H: 32}
	hub, err := NewHub(HubConfig{
		Store: store, Engine: dictionary.NewEngine(nil, nil, nil), Initial: profile,
		Capturer: reportingCapturer{mockCapturer: mockCapturer{png: pngData.Bytes()}, sampled: sampled},
		OCR:      ocr,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		hub.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("o HUD não aguardou os workers no encerramento")
		}
	})
	for _, signal := range []<-chan struct{}{sampled, ocr.started, sampled} {
		select {
		case <-signal:
		case <-ctx.Done():
			t.Fatal("a captura deve continuar durante um OCR em andamento")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("o HUD não encerrou após o cancelamento")
	}
}
