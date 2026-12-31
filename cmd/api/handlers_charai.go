package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/web/templates"
)

var recommendedCharAIModels = []string{
	"zai-org-glm-5",
	"venice-uncensored-role-play",
	"venice-uncensored-1-2",
	"glm-5-3-flash-uncensored",
}

func (s *Server) charAIMaskedStatus() llm.MaskedProfileStatus {
	if s.llmSecrets == nil {
		return llm.DefaultCharAIConfig().ToMaskedStatus(llm.ProfileCharAI)
	}
	return s.llmSecrets.GetMaskedStatus(llm.ProfileCharAI)
}

func (s *Server) defaultCharAIUserName() string {
	for _, key := range []string{"LOCAL_USER_NAME", "LOCAL_USER_EMAIL", "USER"} {
		val := strings.TrimSpace(os.Getenv(key))
		if val == "" {
			continue
		}
		if at := strings.IndexByte(val, '@'); at > 0 {
			val = val[:at]
		}
		if val != "" {
			return val
		}
	}
	return "Usuário"
}

func (s *Server) charAIConfigForCall() (llm.ProfileConfig, error) {
	if s.llmSecrets == nil || s.llmClient == nil {
		return llm.ProfileConfig{}, errors.New("cliente LLM não inicializado")
	}
	return s.llmSecrets.GetProfile(llm.ProfileCharAI)
}

func (s *Server) ensureCharAIStore(w http.ResponseWriter) bool {
	if s.charAIStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "Char AI requer armazenamento local SQLite (STORAGE_MODE=local_first).",
		})
		return false
	}
	return true
}

func (s *Server) handleCharAIPage(w http.ResponseWriter, r *http.Request) {
	status := s.charAIMaskedStatus()
	available := s.charAIStore != nil
	renderTempl(w, r, http.StatusOK, templates.CharAIPage(status, available, s.defaultCharAIUserName()))
}

func (s *Server) handleCharAIStatusAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"store_available":    s.charAIStore != nil,
		"default_user_name":  s.defaultCharAIUserName(),
		"profile":            s.charAIMaskedStatus(),
		"recommended_models": recommendedCharAIModels,
	})
}

type charAIConfigSaveReq struct {
	BaseURL              string `json:"base_url"`
	APIKey               string `json:"api_key"`
	Model                string `json:"model"`
	DefaultMandarinLevel *int   `json:"default_mandarin_level"`
	DefaultMemoryLimit   int    `json:"default_memory_limit"`
}

func (s *Server) handleCharAIConfigSaveAPI(w http.ResponseWriter, r *http.Request) {
	if s.llmSecrets == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento local de credenciais LLM indisponível"})
		return
	}
	var req charAIConfigSaveReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	status, err := s.llmSecrets.SaveProfile(llm.ProfileCharAI, llm.ProfileConfig{
		BaseURL:              strings.TrimSpace(req.BaseURL),
		APIKey:               strings.TrimSpace(req.APIKey),
		Model:                strings.TrimSpace(req.Model),
		DefaultMandarinLevel: req.DefaultMandarinLevel,
		DefaultMemoryLimit:   req.DefaultMemoryLimit,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile": status,
	})
}

func (s *Server) handleCharAIConfigClearKeyAPI(w http.ResponseWriter, r *http.Request) {
	if s.llmSecrets == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento local de credenciais LLM indisponível"})
		return
	}
	status, err := s.llmSecrets.ClearAPIKey(llm.ProfileCharAI)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile": status,
	})
}

func (s *Server) handleCharAIModelsAPI(w http.ResponseWriter, r *http.Request) {
	if s.llmSecrets == nil || s.llmClient == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"models": recommendedCharAIModels,
			"source": "presets",
		})
		return
	}
	cfg, err := s.llmSecrets.GetProfile(llm.ProfileCharAI)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"models":  recommendedCharAIModels,
			"source":  "presets",
			"warning": "Configure a chave primeiro para buscar a lista completa do provedor.",
		})
		return
	}
	fetchCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	models, err := s.llmClient.ListModels(fetchCtx, cfg)
	if err != nil || len(models) == 0 {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"models":  recommendedCharAIModels,
			"source":  "presets",
			"warning": msg,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"models": models,
		"source": "provider",
	})
}

func (s *Server) handleCharAIPersonasListAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	userID := userIDFromContext(r.Context())
	list, err := s.charAIStore.ListCharAIPersonas(r.Context(), userID, s.defaultCharAIUserName())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"personas": list})
}

type charAIPersonaReq struct {
	UserName        string  `json:"user_name"`
	Name            string  `json:"name"`
	Description     string  `json:"description"`
	Scenario        string  `json:"scenario"`
	Characteristics string  `json:"characteristics"`
	SpeechStyle     string  `json:"speech_style"`
	Limitations     string  `json:"limitations"`
	FirstMessage    string  `json:"first_message"`
	SystemPersona   string  `json:"system_persona"`
	Temperature     float64 `json:"temperature"`
}

func (s *Server) handleCharAIPersonasCreateAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	var req charAIPersonaReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userName := strings.TrimSpace(req.UserName)
	if userName == "" {
		userName = s.defaultCharAIUserName()
	}
	userID := userIDFromContext(r.Context())
	saved, err := s.charAIStore.SaveCharAIPersona(r.Context(), userID, localdb.CharAIPersona{
		UserName:        userName,
		Name:            req.Name,
		Description:     req.Description,
		Scenario:        req.Scenario,
		Characteristics: req.Characteristics,
		SpeechStyle:     req.SpeechStyle,
		Limitations:     req.Limitations,
		FirstMessage:    req.FirstMessage,
		SystemPersona:   req.SystemPersona,
		Temperature:     req.Temperature,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleCharAIPersonasUpdateAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req charAIPersonaReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userID := userIDFromContext(r.Context())
	saved, err := s.charAIStore.SaveCharAIPersona(r.Context(), userID, localdb.CharAIPersona{
		ID:              id,
		UserName:        req.UserName,
		Name:            req.Name,
		Description:     req.Description,
		Scenario:        req.Scenario,
		Characteristics: req.Characteristics,
		SpeechStyle:     req.SpeechStyle,
		Limitations:     req.Limitations,
		FirstMessage:    req.FirstMessage,
		SystemPersona:   req.SystemPersona,
		Temperature:     req.Temperature,
	})
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "persona não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleCharAIPersonasDeleteAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	if err := s.charAIStore.DeleteCharAIPersona(r.Context(), userID, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "persona não encontrada"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCharAIThreadsListAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	userID := userIDFromContext(r.Context())
	threads, err := s.charAIStore.ListCharAIThreads(r.Context(), userID, 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": threads})
}

type charAIThreadReq struct {
	PersonaID          *string `json:"persona_id,omitempty"`
	Title              *string `json:"title,omitempty"`
	PromptMode         *string `json:"prompt_mode,omitempty"`
	MandarinLevel      *int    `json:"mandarin_level,omitempty"`
	MemoryLimit        *int    `json:"memory_limit,omitempty"`
	ModelOverride      *string `json:"model_override,omitempty"`
	SceneContext       *string `json:"scene_context,omitempty"`
	MemorySummary      *string `json:"memory_summary,omitempty"`
	AutoSummarize      *bool   `json:"auto_summarize,omitempty"`
	SummarizedMsgCount *int    `json:"summarized_msg_count,omitempty"`
}

func (s *Server) handleCharAIThreadsCreateAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	var req charAIThreadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	status := s.charAIMaskedStatus()
	init := localdb.CharAIThread{
		MandarinLevel: status.DefaultMandarinLevel,
		MemoryLimit:   status.DefaultMemoryLimit,
		PromptMode:    string(status.DefaultPromptMode),
	}
	if req.PersonaID != nil {
		init.PersonaID = *req.PersonaID
	}
	if req.Title != nil {
		init.Title = *req.Title
	}
	if req.MandarinLevel != nil {
		init.MandarinLevel = llm.ClampMandarinLevel(*req.MandarinLevel)
		init.PromptMode = string(llm.ModeForMandarinLevel(init.MandarinLevel))
	} else if req.PromptMode != nil && strings.TrimSpace(*req.PromptMode) != "" {
		mode := llm.NormalizePromptMode(*req.PromptMode)
		init.PromptMode = string(mode)
		if mode == llm.PromptModeZHPref {
			init.MandarinLevel = 4
		}
	}
	if req.MemoryLimit != nil {
		init.MemoryLimit = llm.ClampMemoryLimit(*req.MemoryLimit)
	}
	if req.ModelOverride != nil {
		init.ModelOverride = *req.ModelOverride
	}
	if req.SceneContext != nil {
		init.SceneContext = *req.SceneContext
	}

	userID := userIDFromContext(r.Context())
	th, err := s.charAIStore.CreateCharAIThread(r.Context(), userID, init)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, th)
}

func (s *Server) handleCharAIThreadsUpdateAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req charAIThreadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userID := userIDFromContext(r.Context())
	th, err := s.charAIStore.UpdateCharAIThread(r.Context(), userID, id, localdb.CharAIThreadUpdate{
		PersonaID:          req.PersonaID,
		Title:              req.Title,
		PromptMode:         req.PromptMode,
		MandarinLevel:      req.MandarinLevel,
		MemoryLimit:        req.MemoryLimit,
		ModelOverride:      req.ModelOverride,
		SceneContext:       req.SceneContext,
		MemorySummary:      req.MemorySummary,
		AutoSummarize:      req.AutoSummarize,
		SummarizedMsgCount: req.SummarizedMsgCount,
	})
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, th)
}

func (s *Server) handleCharAIThreadsDeleteAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	if err := s.charAIStore.DeleteCharAIThread(r.Context(), userID, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa não encontrada"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCharAIMessagesListAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	if _, err := s.charAIStore.GetCharAIThread(r.Context(), userID, id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa não encontrada"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	msgs, err := s.charAIStore.ListCharAIMessages(r.Context(), userID, id, 500)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

type charAIMessagePatchReq struct {
	Content  *string `json:"content,omitempty"`
	IsPinned *bool   `json:"is_pinned,omitempty"`
}

func (s *Server) handleCharAIMessagePatchAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	threadID := strings.TrimSpace(r.PathValue("id"))
	msgID := strings.TrimSpace(r.PathValue("msgId"))
	var req charAIMessagePatchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userID := userIDFromContext(r.Context())
	var (
		msg localdb.CharAIMessage
		err error
	)
	if req.Content != nil {
		msg, err = s.charAIStore.UpdateCharAIMessageContent(r.Context(), userID, threadID, msgID, *req.Content)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "mensagem não encontrada"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if req.IsPinned != nil {
		msg, err = s.charAIStore.ToggleCharAIMessagePin(r.Context(), userID, threadID, msgID, *req.IsPinned)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "mensagem não encontrada"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	if req.Content == nil && req.IsPinned == nil {
		msg, err = s.charAIStore.GetCharAIMessage(r.Context(), userID, threadID, msgID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "mensagem não encontrada"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, msg)
}

type charAIChatReq struct {
	Content       string  `json:"content"`
	PromptMode    *string `json:"prompt_mode,omitempty"`
	MandarinLevel *int    `json:"mandarin_level,omitempty"`
	MemoryLimit   *int    `json:"memory_limit,omitempty"`
	ModelOverride *string `json:"model_override,omitempty"`
	PersonaID     *string `json:"persona_id,omitempty"`
	SceneContext  *string `json:"scene_context,omitempty"`
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, event string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
		return err
	}
	if flusher != nil {
		flusher.Flush()
	}
	return nil
}

func (s *Server) streamThreadReplySSE(w http.ResponseWriter, r *http.Request, userID string, thread localdb.CharAIThread, cfg llm.ProfileConfig, userMsgToEmit *localdb.CharAIMessage, extraEvent string, extraPayload any) {
	personaInput := llm.PersonaPromptInput{
		UserName:      s.defaultCharAIUserName(),
		MemorySummary: thread.MemorySummary,
		SceneContext:  thread.SceneContext,
	}
	temperature := 0.85
	personaID := thread.PersonaID
	if personaID != "" {
		if p, pErr := s.charAIStore.GetCharAIPersona(r.Context(), userID, personaID); pErr == nil {
			if strings.TrimSpace(p.UserName) != "" {
				personaInput.UserName = p.UserName
			}
			personaInput.CharName = p.Name
			personaInput.Scenario = p.Scenario
			personaInput.Characteristics = p.Characteristics
			personaInput.SpeechStyle = p.SpeechStyle
			personaInput.Limitations = p.Limitations
			personaInput.LegacySystemPersona = p.SystemPersona
			temperature = p.Temperature
		}
	}

	allMsgs, err := s.charAIStore.ListCharAIMessages(r.Context(), userID, thread.ID, 500)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	history := make([]llm.ChatMessage, 0, len(allMsgs))
	for _, m := range allMsgs {
		history = append(history, llm.ChatMessage{
			Role:    m.Role,
			Content: m.Content,
			Pinned:  m.IsPinned,
		})
	}

	level := llm.ClampMandarinLevel(thread.MandarinLevel)
	memLimit := llm.ClampMemoryLimit(thread.MemoryLimit)
	messages := llm.BuildMessagesWithPins(level, personaInput, history, memLimit)

	model := strings.TrimSpace(thread.ModelOverride)
	if model == "" {
		model = cfg.Model
	}
	metaBytes, _ := json.Marshal(map[string]any{
		"mandarin_level": level,
		"memory_limit":   memLimit,
		"persona_id":     personaID,
		"temperature":    temperature,
		"model":          model,
	})

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if extraEvent != "" {
		_ = writeSSEEvent(w, flusher, extraEvent, extraPayload)
	}
	if userMsgToEmit != nil {
		_ = writeSSEEvent(w, flusher, "user_message", userMsgToEmit)
	}

	tempCopy := temperature
	res, streamErr := s.llmClient.StreamChat(r.Context(), cfg, llm.ChatRequest{
		Model:       model,
		Messages:    messages,
		Temperature: &tempCopy,
	}, func(chunk string) error {
		return writeSSEEvent(w, flusher, "delta", map[string]string{"content": chunk})
	})

	if strings.TrimSpace(res.Content) != "" {
		saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assistantMsg, saveErr := s.charAIStore.AppendCharAIMessage(saveCtx, userID, thread.ID, "assistant", res.Content, res.Model, string(metaBytes))
		if saveErr != nil {
			_ = writeSSEEvent(w, flusher, "error", map[string]string{"error": "falha ao salvar resposta localmente"})
			return
		}
		if streamErr != nil {
			_ = writeSSEEvent(w, flusher, "done", map[string]any{
				"message": assistantMsg,
				"partial": true,
				"warning": streamErr.Error(),
			})
			return
		}
		_ = writeSSEEvent(w, flusher, "done", map[string]any{
			"message": assistantMsg,
			"partial": false,
		})
		return
	}

	if streamErr != nil {
		if errors.Is(streamErr, context.Canceled) {
			return
		}
		_ = writeSSEEvent(w, flusher, "error", map[string]string{"error": streamErr.Error()})
		return
	}
	_ = writeSSEEvent(w, flusher, "done", map[string]any{"partial": false})
}

func (s *Server) handleCharAIChatSSE(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	if s.llmSecrets == nil || s.llmClient == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "cliente LLM não inicializado"})
		return
	}
	cfg, err := s.llmSecrets.GetProfile(llm.ProfileCharAI)
	if err != nil {
		writeJSON(w, http.StatusPreconditionRequired, map[string]string{
			"error": "Perfil char_ai não configurado. Abra Chat → Opções do Char AI para configurar sua chave.",
		})
		return
	}

	threadID := strings.TrimSpace(r.PathValue("id"))
	var req charAIChatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userContent := strings.TrimSpace(req.Content)
	if userContent == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "mensagem vazia"})
		return
	}

	userID := userIDFromContext(r.Context())
	thread, err := s.charAIStore.GetCharAIThread(r.Context(), userID, threadID)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	if req.PromptMode != nil || req.MandarinLevel != nil || req.MemoryLimit != nil || req.ModelOverride != nil || req.PersonaID != nil || req.SceneContext != nil {
		thread, err = s.charAIStore.UpdateCharAIThread(r.Context(), userID, threadID, localdb.CharAIThreadUpdate{
			PersonaID:     req.PersonaID,
			PromptMode:    req.PromptMode,
			MandarinLevel: req.MandarinLevel,
			MemoryLimit:   req.MemoryLimit,
			ModelOverride: req.ModelOverride,
			SceneContext:  req.SceneContext,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}

	metaBytes, _ := json.Marshal(map[string]any{
		"mandarin_level": thread.MandarinLevel,
		"memory_limit":   thread.MemoryLimit,
		"persona_id":     thread.PersonaID,
	})
	userMsg, err := s.charAIStore.AppendCharAIMessage(r.Context(), userID, threadID, "user", userContent, "", string(metaBytes))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.streamThreadReplySSE(w, r, userID, thread, cfg, &userMsg, "", nil)
}

func (s *Server) handleCharAIRewindChatSSE(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	if s.llmSecrets == nil || s.llmClient == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "cliente LLM não inicializado"})
		return
	}
	cfg, err := s.llmSecrets.GetProfile(llm.ProfileCharAI)
	if err != nil {
		writeJSON(w, http.StatusPreconditionRequired, map[string]string{
			"error": "Perfil char_ai não configurado. Abra Chat → Opções do Char AI para configurar sua chave.",
		})
		return
	}

	threadID := strings.TrimSpace(r.PathValue("id"))
	msgID := strings.TrimSpace(r.PathValue("msgId"))
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	userID := userIDFromContext(r.Context())
	thread, err := s.charAIStore.GetCharAIThread(r.Context(), userID, threadID)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	editedMsg, deletedCount, err := s.charAIStore.RewindAndEditCharAIMessage(r.Context(), userID, threadID, msgID, req.Content)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "mensagem não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	s.streamThreadReplySSE(w, r, userID, thread, cfg, nil, "rewound", map[string]any{
		"message":       editedMsg,
		"deleted_count": deletedCount,
	})
}

func (s *Server) handleCharAIRegenerateSSE(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	if s.llmSecrets == nil || s.llmClient == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "cliente LLM não inicializado"})
		return
	}
	cfg, err := s.llmSecrets.GetProfile(llm.ProfileCharAI)
	if err != nil {
		writeJSON(w, http.StatusPreconditionRequired, map[string]string{
			"error": "Perfil char_ai não configurado. Abra Chat → Opções do Char AI para configurar sua chave.",
		})
		return
	}

	threadID := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	thread, err := s.charAIStore.GetCharAIThread(r.Context(), userID, threadID)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	deleted, err := s.charAIStore.DeleteLastAssistantMessage(r.Context(), userID, threadID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.streamThreadReplySSE(w, r, userID, thread, cfg, nil, "regenerated", map[string]any{
		"deleted_last": deleted,
	})
}

func (s *Server) handleCharAISummarizeAPI(w http.ResponseWriter, r *http.Request) {
	if !s.ensureCharAIStore(w) {
		return
	}
	cfg, err := s.charAIConfigForCall()
	if err != nil {
		status := http.StatusPreconditionRequired
		msg := "Perfil char_ai não configurado. Abra Chat → Opções & Chave API para configurar sua chave."
		if s.llmSecrets == nil || s.llmClient == nil {
			status = http.StatusServiceUnavailable
			msg = err.Error()
		}
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}

	threadID := strings.TrimSpace(r.PathValue("id"))
	userID := userIDFromContext(r.Context())
	thread, err := s.charAIStore.GetCharAIThread(r.Context(), userID, threadID)
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conversa não encontrada"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	allMsgs, err := s.charAIStore.ListCharAIMessages(r.Context(), userID, threadID, 500)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if len(allMsgs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "sem mensagens para resumir"})
		return
	}

	memLimit := llm.ClampMemoryLimit(thread.MemoryLimit)
	var targetMsgs []localdb.CharAIMessage
	if len(allMsgs) > memLimit {
		older := allMsgs[:len(allMsgs)-memLimit]
		if len(older) < 4 {
			targetMsgs = allMsgs
		} else {
			if len(older) > 40 {
				older = older[len(older)-40:]
			}
			targetMsgs = older
		}
	} else {
		targetMsgs = allMsgs
	}

	chatMsgs := make([]llm.ChatMessage, 0, len(targetMsgs))
	for _, m := range targetMsgs {
		chatMsgs = append(chatMsgs, llm.ChatMessage{Role: m.Role, Content: m.Content})
	}
	promptMsgs := llm.BuildSummaryMessages(thread.MemorySummary, chatMsgs)
	model := strings.TrimSpace(thread.ModelOverride)
	if model == "" {
		model = cfg.Model
	}
	temp := 0.3
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()

	res, err := s.llmClient.Chat(ctx, cfg, llm.ChatRequest{
		Model:       model,
		Messages:    promptMsgs,
		Temperature: &temp,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}

	summary := strings.TrimSpace(res.Content)
	sumCount := len(allMsgs)
	updated, err := s.charAIStore.UpdateCharAIThread(r.Context(), userID, threadID, localdb.CharAIThreadUpdate{
		MemorySummary:      &summary,
		SummarizedMsgCount: &sumCount,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"thread": updated,
		"model":  res.Model,
	})
}

type charAIExpandPersonaReq struct {
	Target          string `json:"target"`
	Instruction     string `json:"instruction"`
	Name            string `json:"name"`
	UserName        string `json:"user_name"`
	Scenario        string `json:"scenario"`
	Characteristics string `json:"characteristics"`
	SpeechStyle     string `json:"speech_style"`
	Limitations     string `json:"limitations"`
	FirstMessage    string `json:"first_message"`
	SceneContext    string `json:"scene_context"`
}

func (s *Server) handleCharAIExpandPersonaAPI(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.charAIConfigForCall()
	if err != nil {
		status := http.StatusPreconditionRequired
		msg := "Perfil char_ai não configurado. Abra Chat → Opções & Chave API para configurar sua chave."
		if s.llmSecrets == nil || s.llmClient == nil {
			status = http.StatusServiceUnavailable
			msg = err.Error()
		}
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}

	var req charAIExpandPersonaReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}

	target := strings.ToLower(strings.TrimSpace(req.Target))
	switch target {
	case "scenario", "characteristics", "speech_style", "limitations", "first_message", "context":
	default:
		target = "all"
	}

	targetDesc := map[string]string{
		"all":             "todos os campos da ficha (scenario, characteristics, speech_style, limitations, first_message)",
		"scenario":        "apenas o campo 'scenario' (cenário rico, atmosfera, local e gancho de cena)",
		"characteristics": "apenas o campo 'characteristics' (personalidade profunda, motivações, relação e contrastes)",
		"speech_style":    "apenas o campo 'speech_style' (jeito de falar, ritmo, maneirismos e tom)",
		"limitations":     "apenas o campo 'limitations' (limites coerentes para manter o papel autêntico)",
		"first_message":   "apenas o campo 'first_message' (primeira fala envolvente, com ação entre parênteses)",
		"context":         "apenas o campo 'scene_context' (detalhes imediatos da cena atual para guiar o próximo turno)",
	}[target]

	sysPrompt := `Você é um roteirista criativo especialista em construção de personagens e cenários para roleplay em Português do Brasil (PT-BR).
O usuário vai enviar uma BASE (mesmo que curta) com as ideias dele. Sua missão é RESPEITAR integralmente tudo que o usuário definiu e COMPLEXIFICAR/ENRIQUECER com detalhes vívidos, atmosfera, coerência interna, motivações e ganchos naturais de conversa.
Não invente contradizer o que o usuário já escreveu.
Responda APENAS com um objeto JSON válido (sem texto antes ou depois), contendo somente os campos solicitados (` + targetDesc + `).
Chaves permitidas: "scenario", "characteristics", "speech_style", "limitations", "first_message", "scene_context".
Use valores string em PT-BR (para "first_message", pode incluir ações curtas entre parênteses).`

	var base strings.Builder
	fmt.Fprintf(&base, "Alvo para expandir/complexificar: %s\n", target)
	if v := strings.TrimSpace(req.Instruction); v != "" {
		fmt.Fprintf(&base, "Instrução extra do usuário: %s\n", v)
	}
	if v := strings.TrimSpace(req.UserName); v != "" {
		fmt.Fprintf(&base, "Nome do usuário: %s\n", v)
	}
	if v := strings.TrimSpace(req.Name); v != "" {
		fmt.Fprintf(&base, "Nome da personagem: %s\n", v)
	}
	if v := strings.TrimSpace(req.Scenario); v != "" {
		fmt.Fprintf(&base, "Cenário base:\n%s\n", v)
	}
	if v := strings.TrimSpace(req.Characteristics); v != "" {
		fmt.Fprintf(&base, "Características base:\n%s\n", v)
	}
	if v := strings.TrimSpace(req.SpeechStyle); v != "" {
		fmt.Fprintf(&base, "Forma de falar base:\n%s\n", v)
	}
	if v := strings.TrimSpace(req.Limitations); v != "" {
		fmt.Fprintf(&base, "Limitações base:\n%s\n", v)
	}
	if v := strings.TrimSpace(req.FirstMessage); v != "" {
		fmt.Fprintf(&base, "Primeira fala base:\n%s\n", v)
	}
	if v := strings.TrimSpace(req.SceneContext); v != "" {
		fmt.Fprintf(&base, "Contexto atual da cena base:\n%s\n", v)
	}

	temp := 0.75
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	res, err := s.llmClient.Chat(ctx, cfg, llm.ChatRequest{
		Model: cfg.Model,
		Messages: []llm.ChatMessage{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: base.String()},
		},
		Temperature: &temp,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "falha ao consultar Venice: " + err.Error()})
		return
	}

	raw := strings.TrimSpace(res.Content)
	if start := strings.IndexByte(raw, '{'); start >= 0 {
		if end := strings.LastIndexByte(raw, '}'); end > start {
			raw = raw[start : end+1]
		}
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		// Fallback if single targeted field came back as plain text.
		if target != "all" && strings.TrimSpace(res.Content) != "" {
			key := target
			if target == "context" {
				key = "scene_context"
			}
			parsed = map[string]string{key: strings.TrimSpace(res.Content)}
		} else {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "a Venice não retornou JSON válido; tente novamente"})
			return
		}
	}

	allowed := map[string]bool{
		"scenario":        true,
		"characteristics": true,
		"speech_style":    true,
		"limitations":     true,
		"first_message":   true,
		"scene_context":   true,
	}
	fields := make(map[string]string)
	for k, v := range parsed {
		if allowed[k] && strings.TrimSpace(v) != "" {
			fields[k] = strings.TrimSpace(v)
		}
	}
	if len(fields) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "resposta vazia ao expandir personagem"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"fields": fields,
		"model":  res.Model,
	})
}
