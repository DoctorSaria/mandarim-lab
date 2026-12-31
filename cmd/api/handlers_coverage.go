package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/coverage"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/web/templates"
)

func normalizeCoverageTab(raw string) string {
	if strings.TrimSpace(raw) == "words" {
		return "words"
	}
	return "hanzi"
}

func (s *Server) coverageDefaultPace(ctx context.Context, userID string) int {
	cfg, err := s.store.GetUserSettings(ctx, userID)
	if err != nil || cfg.DailyNewHanziLimit <= 0 {
		return 10
	}
	pace := int(cfg.DailyNewHanziLimit)
	if pace > 50 {
		pace = 50
	}
	return pace
}

func (s *Server) collectCustomCoverageTexts(ctx context.Context, userID, profile string) []string {
	if profile != "games" {
		return nil
	}
	var texts []string
	if custom, err := s.store.ListCustomGameSentences(ctx, userID, 200); err == nil {
		for _, c := range custom {
			if strings.TrimSpace(c.ChineseText) != "" {
				texts = append(texts, c.ChineseText)
			}
		}
	}
	if saved, err := s.store.ListReaderTexts(ctx, userID, 30); err == nil {
		for _, t := range saved {
			if strings.TrimSpace(t.Content) != "" {
				texts = append(texts, t.Content)
			}
		}
	}
	return texts
}

func (s *Server) handleCoveragePage(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	tab := normalizeCoverageTab(r.URL.Query().Get("tab"))
	profile := coverage.NormalizeProfile(r.URL.Query().Get("profile"))

	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	customTexts := s.collectCustomCoverageTexts(r.Context(), userID, profile)
	report := coverage.Default().EvaluateWithProfile(known, s.engine, profile, customTexts)
	defaultPace := s.coverageDefaultPace(r.Context(), userID)

	if r.Header.Get("HX-Request") == "true" {
		renderTempl(w, r, http.StatusOK, templates.CoverageContent(report, tab, defaultPace, ""))
		return
	}
	renderTempl(w, r, http.StatusOK, templates.CoveragePage(report, tab, defaultPace))
}

func (s *Server) handleCoverageUnlockTop(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	userID := userIDFromContext(r.Context())
	kind := normalizeCoverageTab(r.FormValue("kind"))
	tab := normalizeCoverageTab(r.FormValue("tab"))
	profile := coverage.NormalizeProfile(r.FormValue("profile"))
	if r.FormValue("tab") == "" {
		tab = kind
	}
	item := strings.TrimSpace(r.FormValue("item"))
	count := 10
	if v, err := strconv.Atoi(r.FormValue("count")); err == nil && v >= 1 && v <= 25 {
		count = v
	}

	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var targets []coverage.FreqItem
	if item != "" {
		if kind == "words" {
			if info, ok := coverage.Default().WordInfo(item); ok {
				targets = []coverage.FreqItem{info}
			} else {
				targets = []coverage.FreqItem{{Text: item}}
			}
		} else {
			if info, ok := coverage.Default().HanziInfo(item); ok {
				targets = []coverage.FreqItem{info}
			} else if utf8.RuneCountInString(item) == 1 {
				targets = []coverage.FreqItem{{Text: item}}
			}
		}
	} else {
		targets = coverage.Default().TopMissingUntracked(kind, known, count)
	}

	added := 0
	var gainPct float64
	for _, t := range targets {
		if kind == "words" {
			res, mErr := s.store.MineVocab(r.Context(), userID, supabase.MineVocabRequest{
				Simplified:  t.Text,
				SourceType:  "manual",
				SourceTitle: "Radar de Cobertura",
			}, s.engine)
			if mErr == nil && res.Created > 0 {
				added++
				gainPct += t.SharePct
			}
		} else {
			res, mErr := s.store.MineHanzi(r.Context(), userID, supabase.MineHanziRequest{
				Literal:     t.Text,
				SourceType:  "manual",
				SourceTitle: "Radar de Cobertura",
			}, nil)
			if mErr == nil && res.Created > 0 {
				added++
				gainPct += t.SharePct
			}
		}
	}

	s.invalidateUserCaches(userID)
	s.triggerSync()

	updatedKnown, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	customTexts := s.collectCustomCoverageTexts(r.Context(), userID, profile)
	report := coverage.Default().EvaluateWithProfile(updatedKnown, s.engine, profile, customTexts)
	defaultPace := s.coverageDefaultPace(r.Context(), userID)

	kindLabel := "Hanzi"
	if kind == "words" {
		kindLabel = "palavras"
	}
	var flash string
	if added == 0 {
		if item != "" {
			flash = fmt.Sprintf("%q já está na sua fila de estudo.", item)
		} else {
			flash = fmt.Sprintf("Todos os %s mais frequentes desse lote já estão no seu SRS.", kindLabel)
		}
	} else if item != "" {
		flash = fmt.Sprintf("%q adicionado ao SRS (aparece %.2f%% das vezes no corpus)!", item, gainPct)
	} else {
		flash = fmt.Sprintf("%d %s de maior impacto adicionados ao SRS (+%.2f%% de cobertura potencial)!", added, kindLabel, gainPct)
	}

	renderTempl(w, r, http.StatusOK, templates.CoverageContent(report, tab, defaultPace, flash))
}

func (s *Server) handleCoverageAPI(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	profile := coverage.NormalizeProfile(r.URL.Query().Get("profile"))
	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	customTexts := s.collectCustomCoverageTexts(r.Context(), userID, profile)
	report := coverage.Default().EvaluateWithProfile(known, s.engine, profile, customTexts)
	writeJSON(w, http.StatusOK, report)
}
