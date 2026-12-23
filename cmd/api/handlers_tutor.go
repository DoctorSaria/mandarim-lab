package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/web/templates"
)

// SetTutor attaches the PC-first synced Tutor AI store (completely isolated from Char AI).
func (s *Server) SetTutor(store TutorStore) {
	s.tutorStore = store
}

func (s *Server) ensureTutorStore(w http.ResponseWriter) bool {
	if s.tutorStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "Tutor AI requer armazenamento local SQLite (STORAGE_MODE=local_first).",
		})
		return false
	}
	return true
}

func (s *Server) tutorMaskedStatus() llm.MaskedProfileStatus {
	if s.llmSecrets == nil {
		return llm.DefaultTutorConfig().ToMaskedStatus(llm.ProfileTutor)
	}
	return s.llmSecrets.GetMaskedStatus(llm.ProfileTutor)
}

func (s *Server) mergeUserWordExamples(ctx context.Context, userID, targetWord string, base []supabase.ExampleSentence) []supabase.ExampleSentence {
	if s.tutorStore == nil || userID == "" || strings.TrimSpace(targetWord) == "" {
		return base
	}
	saved, err := s.tutorStore.ListUserWordExamples(ctx, userID, targetWord)
	if err != nil || len(saved) == 0 {
		return base
	}
	merged := make([]supabase.ExampleSentence, 0, len(saved)+len(base))
	for _, ex := range saved {
		merged = append(merged, supabase.ExampleSentence{
			ExampleID:     ex.ID,
			Source:        ex.Source,
			ChineseText:   ex.ChineseText,
			PinyinText:    ex.PinyinText,
			TranslationPT: ex.TranslationPT,
		})
	}
	return append(merged, base...)
}

func (s *Server) handleTutorPage(w http.ResponseWriter, r *http.Request) {
	status := s.tutorMaskedStatus()
	available := s.tutorStore != nil
	renderTempl(w, r, http.StatusOK, templates.TutorPage(status, available))
}

func (s *Server) handleTutorStatusAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"store_available":    s.tutorStore != nil,
		"profile":            s.tutorMaskedStatus(),
		"recommended_models": llm.RecommendedTutorModels,
	})
}

type tutorConfigSaveReq struct {
	BaseURL                 string `json:"base_url"`
	APIKey                  string `json:"api_key"`
	Model                   string `json:"model"`
	ResponseMode            string `json:"response_mode"`
	PinyinMode              string `json:"pinyin_mode"`
	UseSRSContext           *bool  `json:"use_srs_context"`
	AllowExampleSuggestions *bool  `json:"allow_example_suggestions"`
}

func (s *Server) handleTutorConfigSaveAPI(w http.ResponseWriter, r *http.Request) {
	if s.llmSecrets == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento local de credenciais LLM indisponível"})
		return
	}
	var req tutorConfigSaveReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	status, err := s.llmSecrets.SaveProfile(llm.ProfileTutor, llm.ProfileConfig{
		BaseURL:                 strings.TrimSpace(req.BaseURL),
		APIKey:                  strings.TrimSpace(req.APIKey),
		Model:                   strings.TrimSpace(req.Model),
		ResponseMode:            req.ResponseMode,
		PinyinMode:              req.PinyinMode,
		UseSRSContext:           req.UseSRSContext,
		AllowExampleSuggestions: req.AllowExampleSuggestions,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	// Mirror into synced tutor_config so mobile/extension receive the same Gemini key & defaults (PC-first).
	if s.tutorStore != nil {
		if full, fErr := s.llmSecrets.GetProfile(llm.ProfileTutor); fErr == nil {
			userID := userIDFromContext(r.Context())
			if _, sErr := s.tutorStore.SaveTutorConfig(r.Context(), userID, supabase.TutorConfigRecord{
				BaseURL:                 full.BaseURL,
				APIKey:                  full.APIKey,
				Model:                   full.Model,
				ResponseMode:            status.ResponseMode,
				PinyinMode:              status.PinyinMode,
				UseSRSContext:           status.UseSRSContext,
				AllowExampleSuggestions: status.AllowExampleSuggestions,
			}); sErr == nil {
				s.triggerSync()
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"profile": status})
}

func (s *Server) handleTutorConfigClearKeyAPI(w http.ResponseWriter, r *http.Request) {
	if s.llmSecrets == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento local de credenciais LLM indisponível"})
		return
	}
	status, err := s.llmSecrets.ClearAPIKey(llm.ProfileTutor)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if s.tutorStore != nil {
		userID := userIDFromContext(r.Context())
		if _, sErr := s.tutorStore.SaveTutorConfig(r.Context(), userID, supabase.TutorConfigRecord{
			BaseURL:                 status.BaseURL,
			APIKey:                  "",
			Model:                   status.Model,
			ResponseMode:            status.ResponseMode,
			PinyinMode:              status.PinyinMode,
			UseSRSContext:           status.UseSRSContext,
			AllowExampleSuggestions: status.AllowExampleSuggestions,
		}); sErr == nil {
			s.triggerSync()
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": status})
}

func (s *Server) handleTutorModelsAPI(w http.ResponseWriter, r *http.Request) {
	if s.llmSecrets == nil || s.llmClient == nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": llm.RecommendedTutorModels, "source": "presets"})
		return
	}
	cfg, err := s.llmSecrets.GetProfile(llm.ProfileTutor)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"models":  llm.RecommendedTutorModels,
			"source":  "presets",
			"warning": "Configure sua chave Gemini primeiro para listar modelos do provedor.",
		})
		return
	}
	fetchCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	models, err := s.llmClient.ListGeminiModels(fetchCtx, cfg)
	if err != nil || len(models) == 0 {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"models":  llm.RecommendedTutorModels,
			"source":  "presets",
			"warning": msg,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models, "source": "provider"})
}

func (s *Server) handleTutorThreadsListAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	userID := userIDFromContext(r.Context())
	threads, err := s.tutorStore.ListTutorThreads(r.Context(), userID, kind, 120)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if threads == nil {
		threads = []supabase.TutorThread{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": threads})
}

type tutorThreadReq struct {
	Kind           *string `json:"kind,omitempty"`
	Title          *string `json:"title,omitempty"`
	AnchorSentence *string `json:"anchor_sentence,omitempty"`
	AnchorWord     *string `json:"anchor_word,omitempty"`
	AnchorHanzi    *string `json:"anchor_hanzi,omitempty"`
	SourceLabel    *string `json:"source_label,omitempty"`
	ResponseMode   *string `json:"response_mode,omitempty"`
	PinyinMode     *string `json:"pinyin_mode,omitempty"`
	UseSRSContext  *bool   `json:"use_srs_context,omitempty"`
	ModelOverride  *string `json:"model_override,omitempty"`
}

func (s *Server) handleTutorThreadsCreateAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	var req tutorThreadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	st := s.tutorMaskedStatus()
	init := supabase.TutorThread{
		Kind:          "chat",
		ResponseMode:  st.ResponseMode,
		PinyinMode:    st.PinyinMode,
		UseSRSContext: st.UseSRSContext,
	}
	if req.Kind != nil {
		init.Kind = *req.Kind
	}
	if req.Title != nil {
		init.Title = *req.Title
	}
	if req.AnchorSentence != nil {
		init.AnchorSentence = *req.AnchorSentence
	}
	if req.AnchorWord != nil {
		init.AnchorWord = *req.AnchorWord
	}
	if req.AnchorHanzi != nil {
		init.AnchorHanzi = *req.AnchorHanzi
	}
	if req.SourceLabel != nil {
		init.SourceLabel = *req.SourceLabel
	}
	if req.ResponseMode != nil {
		init.ResponseMode = *req.ResponseMode
	}
	if req.PinyinMode != nil {
		init.PinyinMode = *req.PinyinMode
	}
	if req.UseSRSContext != nil {
		init.UseSRSContext = *req.UseSRSContext
	}
	if req.ModelOverride != nil {
		init.ModelOverride = *req.ModelOverride
	}
	userID := userIDFromContext(r.Context())
	th, err := s.tutorStore.CreateTutorThread(r.Context(), userID, init)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusCreated, th)
}

func (s *Server) handleTutorThreadsUpdateAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req tutorThreadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userID := userIDFromContext(r.Context())
	th, err := s.tutorStore.UpdateTutorThread(r.Context(), userID, id, localdb.TutorThreadUpdate{
		Title:          req.Title,
		AnchorSentence: req.AnchorSentence,
		AnchorWord:     req.AnchorWord,
		AnchorHanzi:    req.AnchorHanzi,
		SourceLabel:    req.SourceLabel,
		ResponseMode:   req.ResponseMode,
		PinyinMode:     req.PinyinMode,
		UseSRSContext:  req.UseSRSContext,
		ModelOverride:  req.ModelOverride,
	})
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa do Tutor não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusOK, th)
}

func (s *Server) handleTutorThreadsDeleteAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	if err := s.tutorStore.DeleteTutorThread(r.Context(), userID, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa do Tutor não encontrada"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTutorMessagesListAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	if _, err := s.tutorStore.GetTutorThread(r.Context(), userID, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa do Tutor não encontrada"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	msgs, err := s.tutorStore.ListTutorMessages(r.Context(), userID, id, 500)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if msgs == nil {
		msgs = []supabase.TutorMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) buildTutorFacts(ctx context.Context, userID, sentence, word, hanzi string, useSRS bool) (dictFacts, srsSummary string) {
	if s.engine == nil {
		return "", ""
	}
	var known *dictionary.UserKnownSnapshot
	if useSRS {
		known, _ = s.getUserKnown(ctx, userID)
	}
	var factLines []string
	if w := strings.TrimSpace(word); w != "" {
		if wl, hl, posList, ok := s.engine.LookupWord(w, known); ok {
			if wl != nil {
				var posCodes []string
				for _, p := range posList {
					posCodes = append(posCodes, p.Code)
				}
				mean := strings.Join(wl.MeaningsEN[:min(3, len(wl.MeaningsEN))], "; ")
				factLines = append(factLines, fmt.Sprintf("Palavra %s [%s] (%s) PoS:%s — %s", wl.Simplified, wl.Traditional, wl.Pinyin, strings.Join(posCodes, ","), mean))
			}
			for _, h := range hl {
				mean := strings.Join(h.MeaningsEN[:min(2, len(h.MeaningsEN))], "; ")
				factLines = append(factLines, fmt.Sprintf("Hanzi %s (%s) radical:%s IDS:%s — %s", h.Literal, strings.Join(h.PinyinReadings, "/"), h.Radical, h.Decomposition, mean))
			}
		}
	}
	if hz := strings.TrimSpace(hanzi); hz != "" && hz != strings.TrimSpace(word) {
		if _, hl, _, ok := s.engine.LookupWord(hz, known); ok && len(hl) > 0 {
			h := hl[0]
			mean := strings.Join(h.MeaningsEN[:min(2, len(h.MeaningsEN))], "; ")
			factLines = append(factLines, fmt.Sprintf("Hanzi em foco %s (%s) radical:%s IDS:%s — %s", h.Literal, strings.Join(h.PinyinReadings, "/"), h.Radical, h.Decomposition, mean))
		}
	}

	var srsLines []string
	if useSRS && known != nil && strings.TrimSpace(sentence) != "" {
		toks := s.engine.Segment(sentence, known)
		var knownWords, learningWords, newWords []string
		seen := make(map[string]bool)
		for _, tok := range toks {
			if !tok.IsChinese || seen[tok.Text] {
				continue
			}
			seen[tok.Text] = true
			status := "none"
			if tok.Word != nil && tok.Word.CardStatus != "" {
				status = tok.Word.CardStatus
			}
			switch status {
			case "review":
				knownWords = append(knownWords, tok.Text)
			case "learning", "relearning":
				learningWords = append(learningWords, tok.Text)
			default:
				newWords = append(newWords, tok.Text)
			}
		}
		if len(knownWords) > 0 {
			srsLines = append(srsLines, "Dominadas: "+strings.Join(knownWords, ", "))
		}
		if len(learningWords) > 0 {
			srsLines = append(srsLines, "Aprendendo: "+strings.Join(learningWords, ", "))
		}
		if len(newWords) > 0 {
			srsLines = append(srsLines, "Novas/fora da fila: "+strings.Join(newWords, ", "))
		}
	}
	return strings.Join(factLines, "\n"), strings.Join(srsLines, "\n")
}

func (s *Server) tutorConfigForCall(ctx context.Context, userID string) (llm.ProfileConfig, llm.MaskedProfileStatus, error) {
	if s.llmSecrets == nil || s.llmClient == nil {
		return llm.ProfileConfig{}, llm.MaskedProfileStatus{}, fmt.Errorf("cliente LLM não inicializado")
	}
	cfg, err := s.llmSecrets.GetProfile(llm.ProfileTutor)
	if err != nil {
		// Fallback only to synced tutor_config (never char_ai!).
		if s.tutorStore != nil {
			if rec, ok, gErr := s.tutorStore.GetTutorConfig(ctx, userID); gErr == nil && ok && strings.TrimSpace(rec.APIKey) != "" {
				useSRS := rec.UseSRSContext
				allowEx := rec.AllowExampleSuggestions
				cfg = llm.ProfileConfig{
					BaseURL:                 rec.BaseURL,
					APIKey:                  rec.APIKey,
					Model:                   rec.Model,
					ResponseMode:            rec.ResponseMode,
					PinyinMode:              rec.PinyinMode,
					UseSRSContext:           &useSRS,
					AllowExampleSuggestions: &allowEx,
				}
				return cfg, cfg.ToMaskedStatus(llm.ProfileTutor), nil
			}
		}
		return llm.ProfileConfig{}, llm.MaskedProfileStatus{}, llm.ErrProfileNotConfigured
	}
	return cfg, s.tutorMaskedStatus(), nil
}

func (s *Server) streamTutorReplySSE(
	w http.ResponseWriter,
	r *http.Request,
	userID string,
	thread supabase.TutorThread,
	cfg llm.ProfileConfig,
	masked llm.MaskedProfileStatus,
	lens llm.TutorLens,
	scopeLabel string,
	userMsgToEmit *supabase.TutorMessage,
	emitThread bool,
) {
	allMsgs, err := s.tutorStore.ListTutorMessages(r.Context(), userID, thread.ID, 120)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	history := make([]llm.ChatMessage, 0, len(allMsgs))
	start := 0
	if len(allMsgs) > 16 {
		start = len(allMsgs) - 16
	}
	for _, m := range allMsgs[start:] {
		history = append(history, llm.ChatMessage{Role: m.Role, Content: m.Content})
	}

	dictFacts, srsSummary := s.buildTutorFacts(r.Context(), userID, thread.AnchorSentence, thread.AnchorWord, thread.AnchorHanzi, thread.UseSRSContext)
	sysPrompt := llm.BuildTutorSystemPrompt(llm.TutorContextInput{
		Kind:          thread.Kind,
		Lens:          lens,
		Sentence:      thread.AnchorSentence,
		Word:          thread.AnchorWord,
		Hanzi:         thread.AnchorHanzi,
		ScopeLabel:    scopeLabel,
		DictFacts:     dictFacts,
		SRSSummary:    srsSummary,
		ResponseMode:  thread.ResponseMode,
		PinyinMode:    thread.PinyinMode,
		AllowExamples: masked.AllowExampleSuggestions,
	})

	model := strings.TrimSpace(thread.ModelOverride)
	if model == "" {
		model = cfg.Model
	}
	metaBytes, _ := json.Marshal(map[string]any{
		"lens":            lens,
		"response_mode":   thread.ResponseMode,
		"pinyin_mode":     thread.PinyinMode,
		"use_srs_context": thread.UseSRSContext,
		"model":           model,
	})

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if emitThread {
		_ = writeSSEEvent(w, flusher, "thread", thread)
	}
	if userMsgToEmit != nil {
		_ = writeSSEEvent(w, flusher, "user_message", userMsgToEmit)
	}

	res, streamErr := s.llmClient.StreamTutorChat(r.Context(), cfg, llm.TutorChatRequest{
		Model:             model,
		SystemInstruction: sysPrompt,
		Messages:          history,
		ResponseMode:      thread.ResponseMode,
	}, func(chunk string) error {
		return writeSSEEvent(w, flusher, "delta", map[string]string{"content": chunk})
	})

	if strings.TrimSpace(res.Content) != "" {
		suggested := llm.ParseTutorExamples(res.Content)
		saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assistantMsg, saveErr := s.tutorStore.AppendTutorMessage(saveCtx, userID, thread.ID, "assistant", string(lens), res.Content, res.Model, string(metaBytes))
		if saveErr != nil {
			_ = writeSSEEvent(w, flusher, "error", map[string]string{"error": "falha ao salvar resposta do Tutor localmente"})
			return
		}
		s.triggerSync()
		donePayload := map[string]any{
			"message":            assistantMsg,
			"thread_id":          thread.ID,
			"partial":            streamErr != nil,
			"suggested_examples": suggested,
		}
		if streamErr != nil {
			donePayload["warning"] = streamErr.Error()
		}
		_ = writeSSEEvent(w, flusher, "done", donePayload)
		return
	}

	if streamErr != nil {
		if errors.Is(streamErr, context.Canceled) {
			return
		}
		_ = writeSSEEvent(w, flusher, "error", map[string]string{"error": streamErr.Error()})
		return
	}
	_ = writeSSEEvent(w, flusher, "done", map[string]any{"thread_id": thread.ID, "partial": false})
}

type tutorAnalyzeReq struct {
	ThreadID      string `json:"thread_id"`
	Lens          string `json:"lens"`
	Sentence      string `json:"sentence"`
	Word          string `json:"word"`
	Hanzi         string `json:"hanzi"`
	Question      string `json:"question"`
	ScopeLabel    string `json:"scope_label"`
	SourceLabel   string `json:"source_label"`
	ResponseMode  string `json:"response_mode"`
	PinyinMode    string `json:"pinyin_mode"`
	UseSRSContext *bool  `json:"use_srs_context"`
	ModelOverride string `json:"model_override"`
}

func (s *Server) handleTutorAnalyzeSSE(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	userID := userIDFromContext(r.Context())
	cfg, masked, err := s.tutorConfigForCall(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusPreconditionRequired, map[string]string{
			"error": "Perfil do Tutor (Gemini) não configurado. Abra Chat → Tutor → Opções para colar sua Gemini API Key.",
		})
		return
	}
	var req tutorAnalyzeReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	lens := llm.NormalizeTutorLens(req.Lens)
	userText := llm.DefaultTutorUserPrompt(lens, req.Sentence, req.Word, req.Hanzi, req.Question)
	if strings.TrimSpace(userText) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "informe uma frase, palavra ou pergunta"})
		return
	}

	var thread supabase.TutorThread
	emitThread := false
	if tid := strings.TrimSpace(req.ThreadID); tid != "" {
		if existing, gErr := s.tutorStore.GetTutorThread(r.Context(), userID, tid); gErr == nil {
			thread = existing
		}
	}
	if thread.ID == "" {
		useSRS := masked.UseSRSContext
		if req.UseSRSContext != nil {
			useSRS = *req.UseSRSContext
		}
		respMode := masked.ResponseMode
		if strings.TrimSpace(req.ResponseMode) != "" {
			respMode = req.ResponseMode
		}
		pyMode := masked.PinyinMode
		if strings.TrimSpace(req.PinyinMode) != "" {
			pyMode = req.PinyinMode
		}
		thread, err = s.tutorStore.CreateTutorThread(r.Context(), userID, supabase.TutorThread{
			Kind:           "context",
			AnchorSentence: req.Sentence,
			AnchorWord:     req.Word,
			AnchorHanzi:    req.Hanzi,
			SourceLabel:    req.SourceLabel,
			ResponseMode:   respMode,
			PinyinMode:     pyMode,
			UseSRSContext:  useSRS,
			ModelOverride:  req.ModelOverride,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		emitThread = true
	}

	metaBytes, _ := json.Marshal(map[string]any{
		"lens":        lens,
		"scope_label": req.ScopeLabel,
		"sentence":    req.Sentence,
		"word":        req.Word,
		"hanzi":       req.Hanzi,
	})
	userMsg, err := s.tutorStore.AppendTutorMessage(r.Context(), userID, thread.ID, "user", string(lens), userText, "", string(metaBytes))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()

	scopeLabel := strings.TrimSpace(req.ScopeLabel)
	if scopeLabel == "" && strings.TrimSpace(req.Sentence) != "" {
		scopeLabel = fmt.Sprintf("só este trecho (%d chars)", len([]rune(req.Sentence)))
	}
	s.streamTutorReplySSE(w, r, userID, thread, cfg, masked, lens, scopeLabel, &userMsg, emitThread)
}

func (s *Server) handleTutorChatSSE(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	userID := userIDFromContext(r.Context())
	cfg, masked, err := s.tutorConfigForCall(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusPreconditionRequired, map[string]string{
			"error": "Perfil do Tutor (Gemini) não configurado. Clique em ⚙️ Opções para colar sua Gemini API Key.",
		})
		return
	}
	threadID := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Content       string  `json:"content"`
		Lens          string  `json:"lens"`
		ScopeLabel    string  `json:"scope_label"`
		ResponseMode  *string `json:"response_mode,omitempty"`
		PinyinMode    *string `json:"pinyin_mode,omitempty"`
		UseSRSContext *bool   `json:"use_srs_context,omitempty"`
		ModelOverride *string `json:"model_override,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userContent := strings.TrimSpace(req.Content)
	if userContent == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "mensagem vazia"})
		return
	}
	thread, err := s.tutorStore.GetTutorThread(r.Context(), userID, threadID)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa do Tutor não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if req.ResponseMode != nil || req.PinyinMode != nil || req.UseSRSContext != nil || req.ModelOverride != nil {
		thread, err = s.tutorStore.UpdateTutorThread(r.Context(), userID, threadID, localdb.TutorThreadUpdate{
			ResponseMode:  req.ResponseMode,
			PinyinMode:    req.PinyinMode,
			UseSRSContext: req.UseSRSContext,
			ModelOverride: req.ModelOverride,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	lens := llm.NormalizeTutorLens(req.Lens)
	userMsg, err := s.tutorStore.AppendTutorMessage(r.Context(), userID, thread.ID, "user", string(lens), userContent, "", "{}")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()
	s.streamTutorReplySSE(w, r, userID, thread, cfg, masked, lens, req.ScopeLabel, &userMsg, false)
}

func (s *Server) handleTutorRegenerateSSE(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	userID := userIDFromContext(r.Context())
	cfg, masked, err := s.tutorConfigForCall(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusPreconditionRequired, map[string]string{
			"error": "Perfil do Tutor (Gemini) não configurado.",
		})
		return
	}
	threadID := strings.TrimSpace(r.PathValue("id"))
	thread, err := s.tutorStore.GetTutorThread(r.Context(), userID, threadID)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa do Tutor não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_, err = s.tutorStore.DeleteLastTutorAssistantMessage(r.Context(), userID, threadID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.streamTutorReplySSE(w, r, userID, thread, cfg, masked, llm.TutorLensFreeQuestion, "", nil, false)
}

func (s *Server) handleTutorExamplesListAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	word := strings.TrimSpace(r.URL.Query().Get("word"))
	userID := userIDFromContext(r.Context())
	items, err := s.tutorStore.ListUserWordExamples(r.Context(), userID, word)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if items == nil {
		items = []supabase.UserWordExample{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"examples": items})
}

func (s *Server) handleTutorExamplesCreateAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	var req struct {
		TargetWord    string `json:"target_word"`
		ChineseText   string `json:"chinese_text"`
		PinyinText    string `json:"pinyin_text"`
		TranslationPT string `json:"translation_pt"`
		Source        string `json:"source"`
		ThreadID      string `json:"thread_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	var tid *string
	if strings.TrimSpace(req.ThreadID) != "" {
		v := strings.TrimSpace(req.ThreadID)
		tid = &v
	}
	userID := userIDFromContext(r.Context())
	saved, err := s.tutorStore.SaveUserWordExample(r.Context(), userID, supabase.UserWordExample{
		TargetWord:    req.TargetWord,
		ChineseText:   req.ChineseText,
		PinyinText:    req.PinyinText,
		TranslationPT: req.TranslationPT,
		Source:        req.Source,
		ThreadID:      tid,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	s.invalidateUserCaches(userID)
	s.triggerSync()
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleTutorExamplesDeleteAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureTutorStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	if err := s.tutorStore.DeleteUserWordExample(r.Context(), userID, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "exemplo não encontrado"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.invalidateUserCaches(userID)
	s.triggerSync()
	w.WriteHeader(http.StatusNoContent)
}
