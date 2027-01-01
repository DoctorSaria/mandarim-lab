package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/coverage"
	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/gametranslator"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/internal/translator"
	"github.com/rubuska/mandarim-lab/web"
	"github.com/rubuska/mandarim-lab/web/templates"
)

type cachedKnownSnapshot struct {
	snap      *dictionary.UserKnownSnapshot
	fetchedAt time.Time
}

// Server serves the 3-layer lexical REST API, local-first audio files, Web SRS UI, and Mobile PWA.
type Server struct {
	engine      *dictionary.Engine
	store       APIStore
	syncCtrl    SyncController
	translator  *translator.Router
	ocr         gametranslator.OCRClient
	charAIStore CharAIStore
	tutorStore   TutorStore
	grammarStore GrammarStore
	mediaStore   MediaStore
	llmSecrets   *llm.SecretStore
	llmClient   *llm.Client
	authMode    string
	mediaDir    string
	supabaseURL string
	audioBucket string

	knownMu    sync.RWMutex
	knownCache map[string]cachedKnownSnapshot

	detailMu         sync.RWMutex
	hanziDetailCache map[string]supabase.HanziDetail

	sidecarMu        sync.Mutex
	sidecarCached    templates.SidecarBadgeStatus
	sidecarCheckedAt time.Time

	ttsEndpoint   string
	ttsHTTPClient *http.Client
}

// SetSyncController attaches the background sync controller for status badges and sync triggers.
func (s *Server) SetSyncController(ctrl SyncController) {
	s.syncCtrl = ctrl
}

// SetTranslator attaches the pluggable translation router (local CTranslate2 + optional cloud API).
func (s *Server) SetTranslator(tr *translator.Router) {
	s.translator = tr
}

// SetOCR attaches an OCR client (typically RapidOCR sidecar on :18766) for on-demand browser OCR.
func (s *Server) SetOCR(client gametranslator.OCRClient) {
	s.ocr = client
}

// SetCharAI attaches the local-only Char AI store, isolated LLM secret store, and OpenAI-compatible client.
func (s *Server) SetCharAI(store CharAIStore, secrets *llm.SecretStore, client *llm.Client) {
	s.charAIStore = store
	s.llmSecrets = secrets
	s.llmClient = client
}

func (s *Server) triggerSync() {
	if s.syncCtrl != nil {
		s.syncCtrl.Trigger()
	}
}

func (s *Server) currentSyncStatus(ctx context.Context) localdb.SyncStatus {
	if s.syncCtrl == nil {
		return localdb.SyncStatus{Mode: "local_first", Online: true, State: "synced"}
	}
	return s.syncCtrl.Status(ctx)
}

func (s *Server) currentSidecarBadge(ctx context.Context) templates.SidecarBadgeStatus {
	s.sidecarMu.Lock()
	if !s.sidecarCheckedAt.IsZero() && time.Since(s.sidecarCheckedAt) < 5*time.Second {
		cached := s.sidecarCached
		s.sidecarMu.Unlock()
		return cached
	}
	s.sidecarMu.Unlock()

	var next templates.SidecarBadgeStatus
	if s.translator == nil {
		next = templates.SidecarBadgeStatus{
			Available: false,
			Message:   "Tradutor não inicializado",
		}
	} else {
		probeCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		providers := s.translator.Status(probeCtx)
		for _, p := range providers {
			if p.Name == translator.ProviderLocalCT2 {
				next = templates.SidecarBadgeStatus{
					Available: p.Available,
					Model:     p.Model,
					Device:    p.Device,
					Message:   p.Message,
				}
				break
			}
		}
	}

	s.sidecarMu.Lock()
	s.sidecarCached = next
	s.sidecarCheckedAt = time.Now()
	s.sidecarMu.Unlock()
	return next
}

// NewServer constructs a configured Server instance.
func NewServer(engine *dictionary.Engine, store APIStore, authMode, mediaDir, supabaseURL, audioBucket string) *Server {
	return &Server{
		engine:           engine,
		store:            store,
		authMode:         authMode,
		mediaDir:         mediaDir,
		supabaseURL:      supabaseURL,
		audioBucket:      audioBucket,
		knownCache:       make(map[string]cachedKnownSnapshot),
		hanziDetailCache: make(map[string]supabase.HanziDetail),
		ttsEndpoint:      defaultTTSEndpoint,
		ttsHTTPClient:    &http.Client{Timeout: 4 * time.Second},
	}
}

// SetTTSEndpoint overrides the online zh-CN TTS endpoint (or disables it when empty, e.g. in offline tests).
func (s *Server) SetTTSEndpoint(endpoint string) {
	s.ttsEndpoint = strings.TrimSpace(endpoint)
}

// Routes registers all HTTP endpoints (JSON API, Web SRS UI, static assets, and local-first media).
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// Web SRS UI (Templ + HTMX) & Android PWA Mobile
	mux.HandleFunc("GET /{$}", s.handleDashboard)
	mux.HandleFunc("POST /dashboard/unlock-hsk", s.handleUnlockHSK)
	mux.HandleFunc("GET /coverage", s.handleCoveragePage)
	mux.HandleFunc("POST /coverage/unlock-top", s.handleCoverageUnlockTop)
	mux.HandleFunc("GET /grammar", s.handleGrammarPage)
	mux.HandleFunc("GET /grammar/lesson/{id}", s.handleGrammarLessonPartial)
	mux.HandleFunc("POST /grammar/progress", s.handleGrammarProgressPost)
	mux.HandleFunc("GET /media-library", s.handleMediaLibraryPage)
	mux.HandleFunc("GET /study", s.handleStudyPage)
	mux.HandleFunc("POST /study/cards/{id}/review", s.handleSubmitReview)
	mux.HandleFunc("POST /study/cards/{id}/confuse", s.handleAddConfusable)
	mux.HandleFunc("GET /radicals", s.handleRadicalsPage)
	mux.HandleFunc("GET /radicals/detail", s.handleRadicalDetail)
	mux.HandleFunc("POST /radicals/unlock", s.handleUnlockRadical)
	mux.HandleFunc("GET /dictionary", s.handleDictionaryPage)
	mux.HandleFunc("GET /dictionary/entry", s.handleDictionaryEntry)
	mux.HandleFunc("POST /dictionary/mine-hanzi", s.handleDictionaryMineHanzi)
	mux.HandleFunc("POST /dictionary/mine-vocab", s.handleDictionaryMineVocab)
	mux.HandleFunc("GET /reader", s.handleReaderPage)
	mux.HandleFunc("POST /reader/analyze", s.handleReaderAnalyze)
	mux.HandleFunc("DELETE /reader/texts/{id}", s.handleReaderDeleteText)
	mux.HandleFunc("GET /reader/inspect", s.handleReaderInspect)
	mux.HandleFunc("POST /reader/unlock-hanzi", s.handleReaderUnlockHanzi)
	mux.HandleFunc("GET /games", s.handleGamesPage)
	mux.HandleFunc("GET /web/hanzi/{char}/drawer", s.handleHanziDrawer)
	mux.HandleFunc("GET /collection", s.handleCollection)
	mux.HandleFunc("DELETE /collection/cards/{id}", s.handleDeleteCard)
	mux.HandleFunc("GET /settings", s.handleSettingsGet)
	mux.HandleFunc("POST /settings", s.handleSettingsPost)
	mux.HandleFunc("GET /charai", s.handleCharAIPage)
	mux.HandleFunc("GET /tutor", s.handleTutorPage)
	mux.HandleFunc("GET /game-hud", s.handleGameHUDGet)
	mux.HandleFunc("POST /game-hud", s.handleGameHUDPost)
	mux.HandleFunc("POST /game-hud/profile", s.handleGameHUDProfilePost)
	mux.HandleFunc("POST /game-hud/default-profile", s.handleGameHUDDefaultProfilePost)
	mux.HandleFunc("POST /game-hud/profile/delete", s.handleGameHUDProfileDeletePost)
	mux.HandleFunc("POST /game-hud/preset", s.handleGameHUDPresetPost)
	mux.HandleFunc("GET /mobile", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/pwa/", http.StatusFound)
	})
	mux.HandleFunc("GET /pwa/config.js", s.handlePWAConfigJS)
	mux.HandleFunc("GET /pwa", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/pwa/", http.StatusMovedPermanently)
	})
	mux.Handle("GET /pwa/", http.StripPrefix("/pwa/", withStaticMime(http.FileServer(http.Dir(resolvePWADir())))))
	mux.HandleFunc("GET /web/sync-badge", s.handleSyncBadge)
	mux.HandleFunc("POST /web/sync-now", s.handleSyncNowWeb)
	mux.HandleFunc("GET /test-page", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "apps/extension/test-page.html")
	})
	mux.Handle("GET /static/{path...}", withStaticMime(http.FileServerFS(web.StaticFS)))

	// REST JSON API (Brave extension, mobile PWA, game translator)
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/sync/status", s.handleSyncStatus)
	mux.HandleFunc("POST /api/v1/sync/now", s.handleSyncNowAPI)
	mux.HandleFunc("POST /api/v1/analyze", s.handleAnalyze)
	mux.HandleFunc("POST /api/v1/dictionary/segment", s.handleSegment)
	mux.HandleFunc("POST /api/v1/dictionary/segment-batch", s.handleSegmentBatch)
	mux.HandleFunc("GET /api/v1/dictionary/search", s.handleDictionarySearchAPI)
	mux.HandleFunc("GET /api/v1/dictionary/lookup", s.handleLookup)
	mux.HandleFunc("GET /api/v1/ime", s.handleIME)
	mux.HandleFunc("GET /api/v1/games/session", s.handleGamesSessionAPI)
	mux.HandleFunc("POST /api/v1/games/check-typing", s.handleGamesCheckTypingAPI)
	mux.HandleFunc("POST /api/v1/games/progress", s.handleGamesProgressAPI)
	mux.HandleFunc("GET /api/v1/games/custom-sentences", s.handleGamesCustomListAPI)
	mux.HandleFunc("POST /api/v1/games/custom-sentences", s.handleGamesCustomCreateAPI)
	mux.HandleFunc("DELETE /api/v1/games/custom-sentences/{id}", s.handleGamesCustomDeleteAPI)
	mux.HandleFunc("GET /api/v1/examples", s.handleExamples)
	mux.HandleFunc("GET /api/v1/hanzi/{char}", s.handleHanziDetail)
	mux.HandleFunc("GET /api/v1/user/known-map", s.handleKnownMap)
	mux.HandleFunc("GET /api/v1/coverage", s.handleCoverageAPI)
	mux.HandleFunc("GET /api/v1/grammar/lessons", s.handleGrammarLessonsListAPI)
	mux.HandleFunc("POST /api/v1/grammar/lessons", s.handleGrammarLessonCreateAPI)
	mux.HandleFunc("DELETE /api/v1/grammar/lessons/{id}", s.handleGrammarLessonDeleteAPI)
	mux.HandleFunc("POST /api/v1/grammar/generate", s.handleGrammarLessonGenerateAPI)
	mux.HandleFunc("GET /api/v1/media/tracks", s.handleMediaTracksListAPI)
	mux.HandleFunc("GET /api/v1/media/lookup", s.handleMediaTrackLookupAPI)
	mux.HandleFunc("GET /api/v1/media/tracks/{key}", s.handleMediaTrackGetAPI)
	mux.HandleFunc("POST /api/v1/media/tracks", s.handleMediaTrackSaveAPI)
	mux.HandleFunc("DELETE /api/v1/media/tracks/{key}", s.handleMediaTrackDeleteAPI)
	mux.HandleFunc("POST /api/v1/media/search-lyrics", s.handleMediaSearchLyricsAPI)
	mux.HandleFunc("POST /api/v1/media/translate-lyrics", s.handleMediaTranslateLyricsAPI)
	mux.HandleFunc("POST /api/v1/cards/mine-hanzi", s.handleMineHanzi)
	mux.HandleFunc("POST /api/v1/cards/mine-vocab", s.handleMineVocab)
	mux.HandleFunc("POST /api/v1/ocr/analyze", s.handleOCRAnalyze)
	mux.HandleFunc("POST /api/v1/translate", s.handleTranslate)
	mux.HandleFunc("GET /api/v1/translate/status", s.handleTranslateStatus)
	mux.HandleFunc("GET /api/v1/charai/status", s.handleCharAIStatusAPI)
	mux.HandleFunc("PUT /api/v1/charai/config", s.handleCharAIConfigSaveAPI)
	mux.HandleFunc("POST /api/v1/charai/config/clear-key", s.handleCharAIConfigClearKeyAPI)
	mux.HandleFunc("GET /api/v1/charai/models", s.handleCharAIModelsAPI)
	mux.HandleFunc("GET /api/v1/charai/personas", s.handleCharAIPersonasListAPI)
	mux.HandleFunc("POST /api/v1/charai/personas", s.handleCharAIPersonasCreateAPI)
	mux.HandleFunc("POST /api/v1/charai/personas/expand", s.handleCharAIExpandPersonaAPI)
	mux.HandleFunc("PUT /api/v1/charai/personas/{id}", s.handleCharAIPersonasUpdateAPI)
	mux.HandleFunc("DELETE /api/v1/charai/personas/{id}", s.handleCharAIPersonasDeleteAPI)
	mux.HandleFunc("GET /api/v1/charai/threads", s.handleCharAIThreadsListAPI)
	mux.HandleFunc("POST /api/v1/charai/threads", s.handleCharAIThreadsCreateAPI)
	mux.HandleFunc("PATCH /api/v1/charai/threads/{id}", s.handleCharAIThreadsUpdateAPI)
	mux.HandleFunc("DELETE /api/v1/charai/threads/{id}", s.handleCharAIThreadsDeleteAPI)
	mux.HandleFunc("GET /api/v1/charai/threads/{id}/messages", s.handleCharAIMessagesListAPI)
	mux.HandleFunc("PATCH /api/v1/charai/threads/{id}/messages/{msgId}", s.handleCharAIMessagePatchAPI)
	mux.HandleFunc("POST /api/v1/charai/threads/{id}/messages/{msgId}/rewind-chat", s.handleCharAIRewindChatSSE)
	mux.HandleFunc("POST /api/v1/charai/threads/{id}/regenerate", s.handleCharAIRegenerateSSE)
	mux.HandleFunc("POST /api/v1/charai/threads/{id}/summarize", s.handleCharAISummarizeAPI)
	mux.HandleFunc("POST /api/v1/charai/threads/{id}/chat", s.handleCharAIChatSSE)
	mux.HandleFunc("GET /api/v1/tutor/status", s.handleTutorStatusAPI)
	mux.HandleFunc("PUT /api/v1/tutor/config", s.handleTutorConfigSaveAPI)
	mux.HandleFunc("POST /api/v1/tutor/config/clear-key", s.handleTutorConfigClearKeyAPI)
	mux.HandleFunc("GET /api/v1/tutor/models", s.handleTutorModelsAPI)
	mux.HandleFunc("GET /api/v1/tutor/threads", s.handleTutorThreadsListAPI)
	mux.HandleFunc("POST /api/v1/tutor/threads", s.handleTutorThreadsCreateAPI)
	mux.HandleFunc("PATCH /api/v1/tutor/threads/{id}", s.handleTutorThreadsUpdateAPI)
	mux.HandleFunc("DELETE /api/v1/tutor/threads/{id}", s.handleTutorThreadsDeleteAPI)
	mux.HandleFunc("GET /api/v1/tutor/threads/{id}/messages", s.handleTutorMessagesListAPI)
	mux.HandleFunc("POST /api/v1/tutor/threads/{id}/chat", s.handleTutorChatSSE)
	mux.HandleFunc("POST /api/v1/tutor/threads/{id}/regenerate", s.handleTutorRegenerateSSE)
	mux.HandleFunc("POST /api/v1/tutor/analyze", s.handleTutorAnalyzeSSE)
	mux.HandleFunc("GET /api/v1/tutor/examples", s.handleTutorExamplesListAPI)
	mux.HandleFunc("POST /api/v1/tutor/examples", s.handleTutorExamplesCreateAPI)
	mux.HandleFunc("DELETE /api/v1/tutor/examples/{id}", s.handleTutorExamplesDeleteAPI)
	mux.HandleFunc("GET /api/v1/tts", s.handleTTS)
	mux.HandleFunc("GET /media/{path...}", s.handleMedia)
	return withCORS(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"auth_mode": s.authMode,
		"engine":    s.engine.Stats(),
	})
}

func (s *Server) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text   string `json:"text"`
		Cursor int    `json:"cursor"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	if req.Text == "" {
		writeError(w, fmt.Errorf("%w: campo text é obrigatório", domain.ErrInvalidInput))
		return
	}

	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}

	res := s.engine.Analyze(req.Text, req.Cursor, known)
	enrichAnalyzeFrequency(&res)
	writeJSON(w, http.StatusOK, res)
}

func enrichTokenFrequency(tok *dictionary.SegmentToken) {
	if tok == nil || !tok.IsChinese {
		return
	}
	idx := coverage.Default()
	for i := range tok.Hanzi {
		if info, ok := idx.HanziInfo(tok.Hanzi[i].Literal); ok {
			tok.Hanzi[i].FreqRank = info.Rank
			tok.Hanzi[i].FreqSharePct = info.SharePct
		}
	}
	if tok.Word != nil {
		if info, ok := idx.WordInfo(tok.Word.Simplified); ok {
			tok.Word.FreqRank = info.Rank
			tok.Word.FreqSharePct = info.SharePct
		}
	}
}

func enrichAnalyzeFrequency(res *dictionary.AnalyzeResult) {
	if res == nil {
		return
	}
	enrichTokenFrequency(res.ActiveToken)
	for i := range res.Tokens {
		enrichTokenFrequency(&res.Tokens[i])
	}
}

func (s *Server) handleSegment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	if req.Text == "" {
		writeError(w, fmt.Errorf("%w: campo text é obrigatório", domain.ErrInvalidInput))
		return
	}

	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}

	tokens := s.engine.Segment(req.Text, known)
	writeJSON(w, http.StatusOK, map[string]any{
		"text":   req.Text,
		"tokens": tokens,
	})
}

func (s *Server) handleSegmentBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Texts []string `json:"texts"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 96*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	if len(req.Texts) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"results": [][]dictionary.SegmentToken{}})
		return
	}
	if len(req.Texts) > 200 {
		req.Texts = req.Texts[:200]
	}

	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}

	results := make([][]dictionary.SegmentToken, len(req.Texts))
	for i, text := range req.Texts {
		if text == "" {
			results[i] = []dictionary.SegmentToken{}
			continue
		}
		results[i] = s.engine.Segment(text, known)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results,
	})
}

func (s *Server) handleExamples(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		writeError(w, fmt.Errorf("%w: parâmetro query text é obrigatório", domain.ErrInvalidInput))
		return
	}
	limit := 3
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v >= 1 && v <= 8 {
		limit = v
	}

	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}

	examples, err := s.store.FindIPlusOneSentences(r.Context(), text, known, limit)
	if err != nil {
		writeError(w, err)
		return
	}
	examples = s.normalizeExamples(examples)
	examples = s.mergeUserWordExamples(r.Context(), userIDFromContext(r.Context()), text, examples)
	if examples == nil {
		examples = []supabase.ExampleSentence{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"text":     text,
		"examples": examples,
	})
}

func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		writeError(w, fmt.Errorf("%w: parâmetro query text é obrigatório", domain.ErrInvalidInput))
		return
	}

	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}

	word, hanzi, pos, found := s.engine.LookupWord(text, known)
	if !found {
		writeError(w, domain.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"text":  text,
		"hanzi": hanzi,
		"word":  word,
		"pos":   pos,
	})
}

func (s *Server) handleHanziDetail(w http.ResponseWriter, r *http.Request) {
	lit := strings.TrimSpace(r.PathValue("char"))
	if utf8.RuneCountInString(lit) != 1 {
		writeError(w, fmt.Errorf("%w: caractere deve ter exatamente 1 runa", domain.ErrInvalidInput))
		return
	}
	runeVal, _ := utf8.DecodeRuneInString(lit)
	if !domain.IsHanzi(runeVal) {
		writeError(w, fmt.Errorf("%w: %q não é um Hanzi CJK válido", domain.ErrInvalidInput, lit))
		return
	}

	userID := userIDFromContext(r.Context())
	cacheKey := userID + "|" + lit

	s.detailMu.RLock()
	cached, ok := s.hanziDetailCache[cacheKey]
	s.detailMu.RUnlock()
	if ok {
		writeJSON(w, http.StatusOK, cached)
		return
	}

	detail, err := s.store.GetHanziDetail(r.Context(), userID, lit)
	if err != nil {
		writeError(w, err)
		return
	}

	s.detailMu.Lock()
	s.hanziDetailCache[cacheKey] = detail
	s.detailMu.Unlock()

	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleKnownMap(w http.ResponseWriter, r *http.Request) {
	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, known)
}

func (s *Server) handleMineHanzi(w http.ResponseWriter, r *http.Request) {
	var req supabase.MineHanziRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, domain.ErrUnauthorized)
		return
	}

	var fallback *domain.Hanzi
	if _, hl, _, ok := s.engine.LookupWord(strings.TrimSpace(req.Literal), nil); ok && len(hl) > 0 {
		fallback = &domain.Hanzi{
			Literal:        hl[0].Literal,
			Traditional:    hl[0].Traditional,
			PinyinReadings: hl[0].PinyinReadings,
			MeaningsEN:     hl[0].MeaningsEN,
			Radical:        hl[0].Radical,
			StrokeCount:    hl[0].StrokeCount,
			Decomposition:  hl[0].Decomposition,
		}
	}

	res, err := s.store.MineHanzi(r.Context(), userID, req, fallback)
	if err != nil {
		writeError(w, err)
		return
	}

	s.invalidateUserCaches(userID, res.Literal)
	s.triggerSync()
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleMineVocab(w http.ResponseWriter, r *http.Request) {
	var req supabase.MineVocabRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, domain.ErrUnauthorized)
		return
	}

	res, err := s.store.MineVocab(r.Context(), userID, req, s.engine)
	if err != nil {
		writeError(w, err)
		return
	}

	var literals []string
	for _, rVal := range domain.ExtractHanziRunes(res.Simplified) {
		literals = append(literals, string(rVal))
	}
	s.invalidateUserCaches(userID, literals...)
	s.triggerSync()
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsRune(rel, '\\') || strings.Contains(r.URL.RawPath, "..") {
		http.NotFound(w, r)
		return
	}

	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		http.NotFound(w, r)
		return
	}

	absMediaDir, err := filepath.Abs(s.mediaDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	absTarget, err := filepath.Abs(filepath.Join(absMediaDir, cleanRel))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	relCheck, err := filepath.Rel(absMediaDir, absTarget)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		http.NotFound(w, r)
		return
	}

	if st, statErr := os.Stat(absTarget); statErr == nil && !st.IsDir() {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		if strings.HasSuffix(strings.ToLower(absTarget), ".mp3") {
			w.Header().Set("Content-Type", "audio/mpeg")
		}
		http.ServeFile(w, r, absTarget)
		return
	}

	if s.supabaseURL != "" && s.audioBucket != "" {
		safeKey := domain.SafeAudioStorageKey(filepath.ToSlash(cleanRel))
		remoteURL := strings.TrimRight(s.supabaseURL, "/") + "/storage/v1/object/public/" + s.audioBucket + "/" + safeKey
		http.Redirect(w, r, remoteURL, http.StatusFound)
		return
	}

	http.NotFound(w, r)
}

func (s *Server) getUserKnown(ctx context.Context, userID string) (*dictionary.UserKnownSnapshot, error) {
	if userID == "" {
		return nil, nil
	}
	s.knownMu.RLock()
	cached, ok := s.knownCache[userID]
	s.knownMu.RUnlock()
	if ok && time.Since(cached.fetchedAt) < 3*time.Second {
		return cached.snap, nil
	}

	snap, err := s.store.LoadUserKnownSnapshot(ctx, userID)
	if err != nil {
		return nil, err
	}

	s.knownMu.Lock()
	s.knownCache[userID] = cachedKnownSnapshot{snap: snap, fetchedAt: time.Now()}
	s.knownMu.Unlock()
	return snap, nil
}

func (s *Server) invalidateUserCaches(userID string, hanziLiterals ...string) {
	s.knownMu.Lock()
	delete(s.knownCache, userID)
	s.knownMu.Unlock()

	if len(hanziLiterals) > 0 {
		s.detailMu.Lock()
		for _, lit := range hanziLiterals {
			delete(s.hanziDetailCache, userID+"|"+lit)
		}
		s.detailMu.Unlock()
	}
}

func withStaticMime(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".wasm") {
			w.Header().Set("Content-Type", "application/wasm")
		} else if strings.HasSuffix(r.URL.Path, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handlePWAConfigJS(w http.ResponseWriter, r *http.Request) {
	bucket := s.audioBucket
	if bucket == "" {
		bucket = "mandarim-audio"
	}
	payload, err := json.Marshal(map[string]string{
		"supabaseUrl":     strings.TrimRight(s.supabaseURL, "/"),
		"supabaseAnonKey": os.Getenv("SUPABASE_ANON_KEY"),
		"audioBucket":     bucket,
	})
	if err != nil {
		writeError(w, fmt.Errorf("falha ao gerar config.js PWA: %w", err))
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "window.__MLAB_CONFIG__ = %s;\n", payload)
}

func resolvePWADir() string {
	for _, candidate := range []string{"apps/pwa", filepath.Join("..", "..", "apps", "pwa")} {
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
	}
	return "apps/pwa"
}

func (s *Server) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.currentSyncStatus(r.Context()))
}

func (s *Server) handleSyncNowAPI(w http.ResponseWriter, r *http.Request) {
	var syncErr string
	if s.syncCtrl != nil {
		if err := s.syncCtrl.SyncNow(r.Context()); err != nil {
			syncErr = err.Error()
		}
	}
	st := s.currentSyncStatus(r.Context())
	if syncErr != "" && st.LastError == "" {
		st.LastError = syncErr
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTranslate(w http.ResponseWriter, r *http.Request) {
	if s.translator == nil {
		writeError(w, fmt.Errorf("%w: tradutor não inicializado no servidor", domain.ErrInvalidInput))
		return
	}
	var req translator.TranslateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	res, err := s.translator.TranslateWithOptions(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTranslateStatus(w http.ResponseWriter, r *http.Request) {
	if s.translator == nil {
		writeJSON(w, http.StatusOK, map[string]any{"providers": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": s.translator.Status(r.Context()),
	})
}
