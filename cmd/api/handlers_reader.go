package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/reader"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/web/templates"
)

func (s *Server) handleReaderPage(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	presets := reader.PresetTexts()
	saved, err := s.store.ListReaderTexts(r.Context(), userID, 20)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var activeID, activePreset, title, rawText string
	textID := strings.TrimSpace(r.URL.Query().Get("id"))
	presetSlug := strings.TrimSpace(r.URL.Query().Get("preset"))

	if textID != "" {
		if item, getErr := s.store.GetReaderText(r.Context(), userID, textID); getErr == nil {
			activeID = item.ID
			title = item.Title
			rawText = item.Content
		}
	}
	if rawText == "" && presetSlug != "" {
		for _, p := range presets {
			if p.Slug == presetSlug {
				activePreset = p.Slug
				title = p.Title
				rawText = p.Content
				break
			}
		}
	}
	if rawText == "" {
		if len(saved) > 0 {
			activeID = saved[0].ID
			title = saved[0].Title
			rawText = saved[0].Content
		} else if len(presets) > 0 {
			activePreset = presets[0].Slug
			title = presets[0].Title
			rawText = presets[0].Content
		}
	}

	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	analysis := reader.Analyze(title, rawText, s.engine, known)
	data := templates.ReaderPageData{
		ActiveID:     activeID,
		ActivePreset: activePreset,
		Presets:      presets,
		SavedTexts:   saved,
		Analysis:     analysis,
	}
	renderTempl(w, r, http.StatusOK, templates.ReaderPage(data))
}

func (s *Server) handleReaderAnalyze(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	activeID := strings.TrimSpace(r.FormValue("id"))
	title := strings.TrimSpace(r.FormValue("title"))
	rawText := r.FormValue("text")
	action := strings.TrimSpace(r.FormValue("action"))

	var flash string
	if action == "save" {
		item, err := s.store.SaveReaderText(r.Context(), userID, activeID, title, rawText)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		activeID = item.ID
		title = item.Title
		rawText = item.Content
		s.triggerSync()
		flash = fmt.Sprintf("✓ Texto %q salvo na sua biblioteca.", item.Title)
	}

	saved, err := s.store.ListReaderTexts(r.Context(), userID, 20)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	analysis := reader.Analyze(title, rawText, s.engine, known)
	data := templates.ReaderPageData{
		ActiveID:   activeID,
		Presets:    reader.PresetTexts(),
		SavedTexts: saved,
		Analysis:   analysis,
		Flash:      flash,
	}
	if r.Header.Get("HX-Request") == "true" {
		renderTempl(w, r, http.StatusOK, templates.ReaderWorkspace(data))
		return
	}
	renderTempl(w, r, http.StatusOK, templates.ReaderPage(data))
}

func (s *Server) handleReaderDeleteText(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		http.Error(w, "id obrigatório", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	if err := s.store.DeleteReaderText(r.Context(), userID, id); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	s.triggerSync()
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleReaderInspect(w http.ResponseWriter, r *http.Request) {
	surface := strings.TrimSpace(r.URL.Query().Get("q"))
	if surface == "" {
		http.Error(w, "parâmetro q obrigatório", http.StatusBadRequest)
		return
	}
	focusChar := strings.TrimSpace(r.URL.Query().Get("char"))
	sentence := strings.TrimSpace(r.URL.Query().Get("sentence"))
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	userID := userIDFromContext(r.Context())

	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	entry := s.buildDictionaryEntryData(r, userID, surface, focusChar, known)
	renderTempl(w, r, http.StatusOK, templates.ReaderInspector(*entry, sentence, title))
}

func (s *Server) handleReaderUnlockHanzi(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	activeID := strings.TrimSpace(r.FormValue("id"))
	title := strings.TrimSpace(r.FormValue("title"))
	rawText := r.FormValue("text")
	singleLit := strings.TrimSpace(r.FormValue("literal"))
	limit, err := strconv.Atoi(strings.TrimSpace(r.FormValue("limit")))
	if err != nil || limit <= 0 || limit > 25 {
		limit = 10
	}

	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	analysis := reader.Analyze(title, rawText, s.engine, known)
	type unlockTarget struct {
		literal  string
		sentence string
	}
	var targets []unlockTarget
	if singleLit != "" {
		sample := ""
		for _, item := range analysis.StudyPlan {
			if item.Literal == singleLit {
				sample = item.SampleSentence
				break
			}
		}
		targets = append(targets, unlockTarget{literal: singleLit, sentence: sample})
	} else {
		for _, item := range analysis.StudyPlan {
			if item.InQueue {
				continue
			}
			targets = append(targets, unlockTarget{literal: item.Literal, sentence: item.SampleSentence})
			if len(targets) >= limit {
				break
			}
		}
	}

	srcTitle := "Leitor i+1"
	if analysis.Title != "" {
		srcTitle = "Leitor i+1: " + analysis.Title
	}
	var added []string
	for _, tgt := range targets {
		var fallback *domain.Hanzi
		if _, hl, _, ok := s.engine.LookupWord(tgt.literal, nil); ok && len(hl) > 0 {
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
		res, mineErr := s.store.MineHanzi(r.Context(), userID, supabase.MineHanziRequest{
			Literal:      tgt.literal,
			SentenceText: tgt.sentence,
			SourceType:   string(domain.SourceManual),
			SourceTitle:  srcTitle,
		}, fallback)
		if mineErr == nil && res.Created > 0 {
			added = append(added, res.Literal)
		} else if mineErr == nil && len(targets) == 1 {
			added = append(added, res.Literal)
		}
	}

	s.invalidateUserCaches(userID, added...)
	s.triggerSync()

	knownAfter, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	saved, err := s.store.ListReaderTexts(r.Context(), userID, 20)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	updatedAnalysis := reader.Analyze(title, rawText, s.engine, knownAfter)
	flash := "Todos os Hanzi novos deste texto já estão no seu SRS."
	if len(added) > 0 {
		flash = fmt.Sprintf("✓ %d Hanzi enfileirados no FSRS: %s", len(added), strings.Join(added, " "))
	}
	data := templates.ReaderPageData{
		ActiveID:   activeID,
		Presets:    reader.PresetTexts(),
		SavedTexts: saved,
		Analysis:   updatedAnalysis,
		Flash:      flash,
	}
	if r.Header.Get("HX-Request") == "true" {
		renderTempl(w, r, http.StatusOK, templates.ReaderWorkspace(data))
		return
	}
	renderTempl(w, r, http.StatusOK, templates.ReaderPage(data))
}
