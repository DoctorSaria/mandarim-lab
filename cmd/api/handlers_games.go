package main

import (
	"encoding/json"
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
	prog, err := s.store.GetGameProgressSummary(r.Context(), userID)
	if err != nil {
		prog = supabase.GameProgressSummary{Level: 1, NextLevelXP: 250}
	}
	renderTempl(w, r, http.StatusOK, templates.GamesPage(stats, prog))
}

func (s *Server) handleGamesSessionAPI(w http.ResponseWriter, r *http.Request) {
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	if mode == "" {
		mode = games.ModeJourney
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
	case games.ModeJourney:
		format := strings.TrimSpace(r.URL.Query().Get("format"))
		track := strings.TrimSpace(r.URL.Query().Get("track"))
		candidates, err := s.store.ListProgressiveGameCandidates(r.Context(), userID, known, track, 900)
		if err != nil {
			writeError(w, err)
			return
		}
		if len(candidates) == 0 && track != games.TrackCustom {
			candidates = fallbackJourneyCandidates()
		}
		sess := games.BuildJourneySession(candidates, s.engine, known, games.JourneyOptions{
			Format: format,
			Track:  track,
			Count:  count,
			Seed:   seed,
			Now:    time.Now().UTC(),
		})
		if prog, pErr := s.store.GetGameProgressSummary(r.Context(), userID); pErr == nil {
			sess.Progress = &prog
		}
		writeJSON(w, http.StatusOK, sess)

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

func (s *Server) handleGamesCheckTypingAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SentenceText string `json:"sentence_text"`
		Answer       string `json:"answer"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	if strings.TrimSpace(req.SentenceText) == "" {
		writeError(w, fmt.Errorf("%w: sentence_text é obrigatório", domain.ErrInvalidInput))
		return
	}
	known, err := s.getUserKnown(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	res := games.CheckTypingAnswer(req.SentenceText, req.Answer, s.engine, known)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGamesProgressAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SentenceKey   string `json:"sentence_key"`
		ChallengeType string `json:"challenge_type"`
		Correct       bool   `json:"correct"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	userID := userIDFromContext(r.Context())
	prog, err := s.store.RecordGameSentenceResult(r.Context(), userID, req.SentenceKey, req.ChallengeType, req.Correct)
	if err != nil {
		writeError(w, err)
		return
	}
	s.triggerSync()
	writeJSON(w, http.StatusOK, prog)
}

func (s *Server) handleGamesCustomListAPI(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	items, err := s.store.ListCustomGameSentences(r.Context(), userID, 100)
	if err != nil {
		writeError(w, err)
		return
	}
	if items == nil {
		items = []supabase.CustomGameSentence{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGamesCustomCreateAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChineseText   string `json:"chinese_text"`
		TranslationPT string `json:"translation_pt"`
		SourceNote    string `json:"source_note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	userID := userIDFromContext(r.Context())
	req.ChineseText = s.engine.ToSimplified(req.ChineseText)
	known, _ := s.getUserKnown(r.Context(), userID)
	phon := games.BuildSentencePhonology(req.ChineseText, s.engine, known)

	item, err := s.store.AddCustomGameSentence(r.Context(), userID, req.ChineseText, phon.DisplayPinyinMarks, req.TranslationPT, req.SourceNote)
	if err != nil {
		writeError(w, err)
		return
	}
	s.triggerSync()
	prog, _ := s.store.GetGameProgressSummary(r.Context(), userID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"item":     item,
		"progress": prog,
	})
}

func (s *Server) handleGamesCustomDeleteAPI(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, fmt.Errorf("%w: id obrigatório", domain.ErrInvalidInput))
		return
	}
	userID := userIDFromContext(r.Context())
	if err := s.store.DeleteCustomGameSentence(r.Context(), userID, id); err != nil {
		writeError(w, err)
		return
	}
	s.triggerSync()
	prog, _ := s.store.GetGameProgressSummary(r.Context(), userID)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id, "progress": prog})
}

func fallbackJourneyCandidates() []supabase.GameCandidateSentence {
	return []supabase.GameCandidateSentence{
		{
			ExampleSentence: supabase.ExampleSentence{TatoebaID: 1, ChineseText: "我今天和朋友一起去学校学习中文。", TranslationPT: "Hoje vou à escola estudar chinês junto com meus amigos."},
			SentenceKey:     "tat:1",
			Source:          "tatoeba",
		},
		{
			ExampleSentence: supabase.ExampleSentence{TatoebaID: 2, ChineseText: "我们明天下午去书店买一本新书吧。", TranslationPT: "Vamos à livraria amanhã à tarde comprar um livro novo."},
			SentenceKey:     "tat:2",
			Source:          "tatoeba",
		},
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
