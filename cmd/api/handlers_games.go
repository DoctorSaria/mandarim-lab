package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/games"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/web/templates"
)

func (s *Server) handleGamesPage(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	stats, err := s.store.GetDashboardStats(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	renderTempl(w, r, http.StatusOK, templates.GamesPage(stats))
}

func (s *Server) handleGamesSessionAPI(w http.ResponseWriter, r *http.Request) {
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	if mode == "" {
		mode = games.ModeSentenceBuilder
	}
	count, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("count")))
	if count <= 0 || count > 20 {
		count = 10
	}

	userID := userIDFromContext(r.Context())
	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		writeError(w, err)
		return
	}
	seed := time.Now().UnixNano()

	switch mode {
	case games.ModeSentenceBuilder:
		sentences, err := s.store.ListGameSentences(r.Context(), known, count*2)
		if err != nil {
			writeError(w, err)
			return
		}
		if len(sentences) == 0 {
			sentences = []supabase.ExampleSentence{
				{TatoebaID: 1, ChineseText: "我喜欢学习中文。", PinyinText: "Wǒ xǐhuan xuéxí Zhōngwén.", TranslationPT: "Eu gosto de estudar chinês.", KnownPercent: 100},
				{TatoebaID: 2, ChineseText: "你今天去哪里？", PinyinText: "Nǐ jīntiān qù nǎlǐ?", TranslationPT: "Aonde você vai hoje?", KnownPercent: 100},
			}
		}
		sess := games.BuildSentenceBuilderSession(sentences, s.engine, known, count, seed)
		writeJSON(w, http.StatusOK, sess)

	case games.ModeAudioConfusables:
		confs, err := s.store.LoadConfusablesMap(r.Context(), userID)
		if err != nil {
			writeError(w, err)
			return
		}
		items := s.collectAudioQuizItems(r, userID, known)
		sess := games.BuildAudioConfusablesSession(items, confs, s.engine, count, seed)
		writeJSON(w, http.StatusOK, sess)

	case games.ModeRadicalSprint:
		rads, err := s.store.ListRadicals(r.Context(), userID, "", 0)
		if err != nil {
			writeError(w, err)
			return
		}
		sess := games.BuildRadicalSprintSession(rads, count, seed)
		writeJSON(w, http.StatusOK, sess)

	default:
		writeError(w, fmt.Errorf("%w: modo de jogo inválido %q", domain.ErrInvalidInput, mode))
	}
}

func (s *Server) collectAudioQuizItems(r *http.Request, userID string, known *dictionary.UserKnownSnapshot) []games.AudioQuizItem {
	cards, err := s.store.ListUserCards(r.Context(), userID, "", "all", 80)
	seen := make(map[string]struct{}, 64)
	var items []games.AudioQuizItem

	if err == nil {
		for _, c := range cards {
			if c.DisplayText == "" {
				continue
			}
			if _, dup := seen[c.DisplayText]; dup {
				continue
			}
			w, _, _, ok := s.engine.LookupWord(c.DisplayText, known)
			audioURL := ""
			if ok && w != nil {
				audioURL = w.AudioURL
			}
			seen[c.DisplayText] = struct{}{}
			items = append(items, games.AudioQuizItem{
				Literal:  c.DisplayText,
				Pinyin:   c.Pinyin,
				Meaning:  c.MeaningPreview,
				AudioURL: audioURL,
			})
		}
	}

	if len(items) < 12 {
		for _, hit := range s.engine.Search(dictionary.SearchQuery{HSKLevel: 1, Limit: 30}, known) {
			if _, dup := seen[hit.Simplified]; dup {
				continue
			}
			seen[hit.Simplified] = struct{}{}
			mean := ""
			if len(hit.MeaningsEN) > 0 {
				mean = hit.MeaningsEN[0]
			}
			items = append(items, games.AudioQuizItem{
				Literal:  hit.Simplified,
				Pinyin:   hit.Pinyin,
				Meaning:  mean,
				AudioURL: hit.AudioURL,
			})
		}
	}
	return items
}
