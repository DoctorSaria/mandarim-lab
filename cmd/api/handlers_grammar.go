package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/grammar"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/web/templates"
)

// SetGrammar attaches the GrammarStore for the evolving grammar & doubts course.
func (s *Server) SetGrammar(store GrammarStore) {
	s.grammarStore = store
}

func (s *Server) loadGrammarData(ctx context.Context, userID string) ([]grammar.Lesson, map[string]grammar.Progress) {
	if s.grammarStore == nil {
		return nil, map[string]grammar.Progress{}
	}
	custom, err := s.grammarStore.ListGrammarLessons(ctx, userID)
	if err != nil {
		custom = nil
	}
	prog, err := s.grammarStore.ListGrammarProgress(ctx, userID)
	if err != nil || prog == nil {
		prog = map[string]grammar.Progress{}
	}
	return custom, prog
}

func (s *Server) hasGeminiTutorKey(ctx context.Context, userID string) bool {
	if s.llmSecrets != nil {
		if _, err := s.llmSecrets.GetProfile(llm.ProfileTutor); err == nil {
			return true
		}
	}
	if s.tutorStore != nil {
		if rec, ok, err := s.tutorStore.GetTutorConfig(ctx, userID); err == nil && ok && strings.TrimSpace(rec.APIKey) != "" {
			return true
		}
	}
	return false
}

func pickActiveLesson(cv grammar.CourseView, requestedID string) *grammar.LessonView {
	if requestedID != "" {
		for i := range cv.AllLessons {
			if cv.AllLessons[i].ID == requestedID {
				return &cv.AllLessons[i]
			}
		}
	}
	if len(cv.AllLessons) > 0 {
		return &cv.AllLessons[0]
	}
	return nil
}

func (s *Server) handleGrammarPage(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	track := strings.TrimSpace(r.URL.Query().Get("track"))
	if track == "" {
		track = "all"
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	lessonID := strings.TrimSpace(r.URL.Query().Get("lesson"))

	custom, prog := s.loadGrammarData(r.Context(), userID)
	cv := grammar.MergeCourse(custom, prog, track, q)
	// Keep full course lookup if a specific lesson ID was requested while filtered
	active := pickActiveLesson(cv, lessonID)
	if active == nil && lessonID != "" {
		full := grammar.MergeCourse(custom, prog, "all", "")
		active = pickActiveLesson(full, lessonID)
	}

	if r.Header.Get("HX-Request") == "true" {
		renderTempl(w, r, http.StatusOK, templates.GrammarCatalogAndDetail(cv, active, track, q))
		return
	}
	renderTempl(w, r, http.StatusOK, templates.GrammarPage(cv, active, track, q, s.hasGeminiTutorKey(r.Context(), userID)))
}

func (s *Server) handleGrammarLessonPartial(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	lessonID := strings.TrimSpace(r.PathValue("id"))
	custom, prog := s.loadGrammarData(r.Context(), userID)
	cv := grammar.MergeCourse(custom, prog, "all", "")
	active := pickActiveLesson(cv, lessonID)
	if active == nil {
		http.Error(w, "aula não encontrada", http.StatusNotFound)
		return
	}
	renderTempl(w, r, http.StatusOK, templates.GrammarLessonDetail(*active, ""))
}

func (s *Server) handleGrammarProgressPost(w http.ResponseWriter, r *http.Request) {
	if s.grammarStore == nil {
		http.Error(w, "armazenamento de gramática indisponível", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	lessonID := strings.TrimSpace(r.FormValue("lesson_id"))
	status := grammar.NormalizeStatus(r.FormValue("status"))
	if lessonID == "" {
		http.Error(w, "lesson_id obrigatório", http.StatusBadRequest)
		return
	}
	quizPassed := r.FormValue("quiz_passed") == "true"

	_, existingProg := s.loadGrammarData(r.Context(), userID)
	prev := existingProg[lessonID]
	if r.FormValue("quiz_passed") == "" {
		quizPassed = prev.QuizPassed
	}

	if err := s.grammarStore.SaveGrammarProgress(r.Context(), userID, lessonID, grammar.Progress{
		Status:     status,
		QuizPassed: quizPassed,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.triggerSync()

	custom, prog := s.loadGrammarData(r.Context(), userID)
	cv := grammar.MergeCourse(custom, prog, "all", "")
	active := pickActiveLesson(cv, lessonID)
	if active == nil {
		http.Error(w, "aula não encontrada", http.StatusNotFound)
		return
	}
	flash := "Progresso atualizado!"
	switch status {
	case "mastered":
		flash = "✓ Aula marcada como dominada!"
	case "studying":
		flash = "● Aula marcada como em estudo."
	}
	renderTempl(w, r, http.StatusOK, templates.GrammarLessonDetail(*active, flash))
}

func (s *Server) handleGrammarLessonsListAPI(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	track := strings.TrimSpace(r.URL.Query().Get("track"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	custom, prog := s.loadGrammarData(r.Context(), userID)
	cv := grammar.MergeCourse(custom, prog, track, q)
	writeJSON(w, http.StatusOK, cv)
}

func (s *Server) handleGrammarLessonCreateAPI(w http.ResponseWriter, r *http.Request) {
	if s.grammarStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento de gramática indisponível"})
		return
	}
	var lesson grammar.Lesson
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024)).Decode(&lesson); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	lesson = grammar.SanitizeCustomLesson(lesson, "")
	if lesson.Title == "" || lesson.Summary == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title e summary são obrigatórios"})
		return
	}
	userID := userIDFromContext(r.Context())
	saved, err := s.grammarStore.SaveGrammarLesson(r.Context(), userID, lesson)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusCreated, map[string]any{"lesson": saved})
}

func (s *Server) handleGrammarLessonDeleteAPI(w http.ResponseWriter, r *http.Request) {
	if s.grammarStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "armazenamento de gramática indisponível"})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id obrigatório"})
		return
	}
	userID := userIDFromContext(r.Context())
	if err := s.grammarStore.DeleteGrammarLesson(r.Context(), userID, id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

type grammarGenerateReq struct {
	Topic string `json:"topic"`
	Track string `json:"track"`
	Notes string `json:"notes"`
}

func (s *Server) handleGrammarLessonGenerateAPI(w http.ResponseWriter, r *http.Request) {
	if s.grammarStore == nil || s.llmClient == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "gerador Gemini indisponível"})
		return
	}
	userID := userIDFromContext(r.Context())
	cfg, _, err := s.tutorConfigForCall(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusPreconditionRequired, map[string]string{
			"error": "Configure sua Gemini API Key em Chat → Tutor AI → Opções antes de gerar aulas.",
		})
		return
	}
	var req grammarGenerateReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	topic := strings.TrimSpace(req.Topic)
	if topic == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "informe o tema ou dúvida para criar a aula"})
		return
	}
	track := grammar.NormalizeTrack(req.Track)

	sysPrompt := `Você é um professor especialista em Mandarim Simplificado (Putonghua Mainland) criando aulas para brasileiros em PT-BR.
Responda APENAS com um único bloco :::lesson ... ::: contendo um JSON válido exatamente neste esquema:
:::lesson
{"title":"Título curto e memorável em PT-BR","track":"` + track + `","hsk_level":2,"pattern":"Fórmula visual do padrão","summary":"Explicação clara e direta (2-4 frases)","uses":[{"label":"Uso 1","detail":"Explicação clara"},{"label":"Uso 2","detail":"Explicação clara"}],"examples":[{"zh":"Frase natural em 简体字。","pinyin":"Pinyin com tons e sandhi.","pt":"Tradução natural em PT-BR.","note":"Nota curta."}],"pitfall":"Principal armadilha ou erro de brasileiros","quiz":[{"prompt":"Pergunta objetiva?","options":["Opção A","Opção B","Opção C"],"answer":0,"explain":"Explicação direta."}],"tags":["tag1","tag2"]}
:::
Inclua 3 a 5 usos/nuances (quando fizer sentido), 3 a 4 exemplos práticos, 1 armadilha valiosa e 2 perguntas de quiz.`

	userPrompt := fmt.Sprintf("Crie uma aula completa sobre: %s\nTrilha preferida: %s", topic, track)
	if notes := strings.TrimSpace(req.Notes); notes != "" {
		userPrompt += "\nContexto / dúvida específica do aluno: " + notes
	}

	callCtx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, err := s.llmClient.StreamTutorChat(callCtx, cfg, llm.TutorChatRequest{
		Model:             cfg.Model,
		SystemInstruction: sysPrompt,
		Messages: []llm.ChatMessage{
			{Role: "user", Content: userPrompt},
		},
		ResponseMode: "detailed",
	}, nil)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "falha ao consultar Gemini: " + err.Error()})
		return
	}

	lessons, _ := grammar.ParseLessonBlocks(res.Content)
	if len(lessons) == 0 {
		// Fallback: try parsing the whole reply directly as JSON.
		raw := strings.TrimSpace(res.Content)
		raw = strings.TrimPrefix(raw, "```json")
		raw = strings.TrimPrefix(raw, "```")
		raw = strings.TrimSuffix(raw, "```")
		var fallback grammar.Lesson
		if jErr := json.Unmarshal([]byte(strings.TrimSpace(raw)), &fallback); jErr == nil && fallback.Title != "" && fallback.Summary != "" {
			lessons = []grammar.Lesson{grammar.SanitizeCustomLesson(fallback, "")}
		}
	}
	if len(lessons) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "a IA não retornou a aula em formato estruturado válido; tente novamente"})
		return
	}

	lesson := lessons[0]
	lesson.Track = track
	lesson.Source = "tutor_ai"
	saved, err := s.grammarStore.SaveGrammarLesson(r.Context(), userID, lesson)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusCreated, map[string]any{"lesson": saved})
}
