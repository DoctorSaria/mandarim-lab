package main

import (
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/rubuska/mandarim-lab/internal/coverage"
	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/web/templates"
)

func parseDictionaryQuery(r *http.Request) dictionary.SearchQuery {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rad := strings.TrimSpace(r.URL.Query().Get("radical"))
	strokes, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("strokes")))
	hsk, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("hsk")))
	reg := dictionary.NormalizeRegisterFilter(r.URL.Query().Get("register"))
	unseen := r.URL.Query().Get("unseen") == "1" || r.URL.Query().Get("unseen") == "true"
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	if limit <= 0 {
		limit = 40
	}
	return dictionary.SearchQuery{
		Text:       q,
		Radical:    rad,
		Strokes:    strokes,
		HSKLevel:   hsk,
		Register:   reg,
		UnseenOnly: unseen,
		Limit:      limit,
	}
}

func (s *Server) handleDictionarySearchAPI(w http.ResponseWriter, r *http.Request) {
	sq := parseDictionaryQuery(r)
	userID := userIDFromContext(r.Context())
	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		writeError(w, err)
		return
	}
	hits := s.engine.Search(sq, known)
	if hits == nil {
		hits = []dictionary.SearchHit{}
	}
	resp := map[string]any{
		"query": sq.Text,
		"count": len(hits),
		"hits":  hits,
	}
	if variant := s.engine.AnalyzeScriptVariant(sq.Text); variant.Kind != dictionary.VariantNone {
		resp["variant"] = variant
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDictionaryPage(w http.ResponseWriter, r *http.Request) {
	sq := parseDictionaryQuery(r)
	userID := userIDFromContext(r.Context())
	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var hits []dictionary.SearchHit
	if sq.Text != "" || sq.Radical != "" || sq.Strokes > 0 || sq.HSKLevel != 0 || sq.Register != "" || sq.UnseenOnly {
		hits = s.engine.Search(sq, known)
	} else {
		hits = s.engine.Search(dictionary.SearchQuery{HSKLevel: 1, Limit: 20}, known)
	}

	var variant *dictionary.ScriptVariantInfo
	if sq.Text != "" {
		v := s.engine.AnalyzeScriptVariant(sq.Text)
		if v.Kind != dictionary.VariantNone {
			variant = &v
		}
	}

	if r.Header.Get("HX-Request") == "true" {
		renderTempl(w, r, http.StatusOK, templates.DictionaryResults(hits, sq.Text, variant))
		return
	}

	var entry *templates.DictionaryEntryData
	if len(hits) > 0 && strings.TrimSpace(sq.Text) != "" {
		entrySurface := sq.Text
		if variant == nil {
			entrySurface = hits[0].Simplified
		}
		entry = s.buildDictionaryEntryData(r, userID, entrySurface, "", known)
	}
	regCounts, nonHSKTotal := s.engine.RegisterCounts()
	renderTempl(w, r, http.StatusOK, templates.DictionaryPage(sq.Text, sq.Radical, sq.Strokes, sq.HSKLevel, sq.Register, sq.UnseenOnly, regCounts, nonHSKTotal, hits, entry, variant))
}

func (s *Server) handleDictionaryEntry(w http.ResponseWriter, r *http.Request) {
	surface := strings.TrimSpace(r.URL.Query().Get("q"))
	if surface == "" {
		http.Error(w, "parâmetro q obrigatório", http.StatusBadRequest)
		return
	}
	focusChar := strings.TrimSpace(r.URL.Query().Get("char"))
	userID := userIDFromContext(r.Context())
	known, err := s.getUserKnown(r.Context(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	data := s.buildDictionaryEntryData(r, userID, surface, focusChar, known)
	data.Sentence = strings.TrimSpace(r.URL.Query().Get("sentence"))
	if strings.TrimSpace(r.URL.Query().Get("target")) == "pleco-overlay-body" {
		data.TargetID = "pleco-overlay-body"
		data.FeedbackID = "pleco-overlay-feedback"
	}
	renderTempl(w, r, http.StatusOK, templates.DictionaryEntryDetail(*data))
}

func (s *Server) buildDictionaryEntryData(
	r *http.Request,
	userID, surface, focusChar string,
	known *dictionary.UserKnownSnapshot,
) *templates.DictionaryEntryData {
	var variant *dictionary.ScriptVariantInfo
	lookupSurface := surface
	if v := s.engine.AnalyzeScriptVariant(surface); v.Kind != dictionary.VariantNone && v.Simplified != "" {
		variant = &v
		lookupSurface = v.Simplified
	}
	if focusChar != "" {
		if fv := s.engine.AnalyzeScriptVariant(focusChar); fv.Kind != dictionary.VariantNone && fv.Simplified != "" {
			focusChar = fv.Simplified
		}
	}

	word, hanziList, pos, _ := s.engine.LookupWord(lookupSurface, known)
	if focusChar == "" && len(hanziList) > 0 {
		focusChar = hanziList[0].Literal
	}

	var activeDetail *supabase.HanziDetail
	var confs []dictionary.ConfusableHint
	var family []dictionary.SearchHit
	if focusChar != "" {
		if det, err := s.store.GetHanziDetail(r.Context(), userID, focusChar); err == nil {
			activeDetail = &det
		}
		confs, _ = s.store.GetConfusablesForHanzi(r.Context(), userID, focusChar)
		family = s.engine.FindWordsContainingHanzi(focusChar, known, 16)
	}

	examples, _ := s.store.FindIPlusOneSentences(r.Context(), lookupSurface, known, 3)
	examples = s.normalizeExamples(examples)
	examples = s.mergeUserWordExamples(r.Context(), userID, lookupSurface, examples)

	var wordFreq, hanziFreq *coverage.FreqItem
	if wf, ok := coverage.Default().WordInfo(lookupSurface); ok {
		wordFreq = &wf
	}
	if focusChar != "" {
		if hf, ok := coverage.Default().HanziInfo(focusChar); ok {
			hanziFreq = &hf
		}
	}

	return &templates.DictionaryEntryData{
		Surface:      lookupSurface,
		Variant:      variant,
		FocusChar:    focusChar,
		Word:         word,
		WordFreq:     wordFreq,
		Hanzi:        hanziList,
		HanziFreq:    hanziFreq,
		PoS:          pos,
		ActiveDetail: activeDetail,
		Confusables:  confs,
		FamilyWords:  family,
		Examples:     examples,
	}
}

func (s *Server) handleDictionaryMineHanzi(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	lit := strings.TrimSpace(r.FormValue("literal"))
	sent := strings.TrimSpace(r.FormValue("sentence"))
	sourceTitle := strings.TrimSpace(r.FormValue("source_title"))
	if sourceTitle == "" {
		sourceTitle = "Dicionário Pleco"
	}
	userID := userIDFromContext(r.Context())

	var fallback *domain.Hanzi
	if _, hl, _, ok := s.engine.LookupWord(lit, nil); ok && len(hl) > 0 {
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
	mineRes, err := s.store.MineHanzi(r.Context(), userID, supabase.MineHanziRequest{
		Literal:      lit,
		SentenceText: sent,
		SourceType:   string(domain.SourceManual),
		SourceTitle:  sourceTitle,
	}, fallback)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.invalidateUserCaches(userID)
	s.triggerSync()

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if mineRes.Created == 0 {
		_, _ = fmt.Fprintf(w, `<div class="flash">✓ Hanzi <strong>%s</strong> já está nos seus cards de estudo!</div>`, html.EscapeString(lit))
		return
	}
	_, _ = fmt.Fprintf(w, `<div class="flash">✓ Hanzi <strong>%s</strong> incluído na sua fila de estudo!</div>`, html.EscapeString(lit))
}

func (s *Server) handleDictionaryMineVocab(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	simp := strings.TrimSpace(r.FormValue("simplified"))
	trad := strings.TrimSpace(r.FormValue("traditional"))
	py := strings.TrimSpace(r.FormValue("pinyin"))
	sent := strings.TrimSpace(r.FormValue("sentence"))
	if sent == "" {
		sent = simp
	}
	sourceTitle := strings.TrimSpace(r.FormValue("source_title"))
	if sourceTitle == "" {
		sourceTitle = "Dicionário Pleco"
	}
	meanRaw := strings.TrimSpace(r.FormValue("meanings_en"))
	var meanings []string
	if meanRaw != "" {
		meanings = strings.Split(meanRaw, "||")
	}
	userID := userIDFromContext(r.Context())

	res, err := s.store.MineVocab(r.Context(), userID, supabase.MineVocabRequest{
		Simplified:   simp,
		Traditional:  trad,
		Pinyin:       py,
		MeaningsEN:   meanings,
		SentenceText: sent,
		SourceType:   string(domain.SourceManual),
		SourceTitle:  sourceTitle,
	}, s.engine)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.invalidateUserCaches(userID)
	s.triggerSync()

	extra := ""
	if len(res.EnqueuedHanzi) > 0 {
		extra = " (+ Hanzi na fila: " + html.EscapeString(strings.Join(res.EnqueuedHanzi, " ")) + ")"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if res.Created == 0 {
		_, _ = fmt.Fprintf(w, `<div class="flash">✓ <strong>%s</strong> já está nos seus cards de estudo!</div>`, html.EscapeString(simp))
		return
	}
	_, _ = fmt.Fprintf(w, `<div class="flash">✓ <strong>%s</strong> incluída na sua fila de estudo!%s</div>`, html.EscapeString(simp), extra)
}

func (s *Server) handleIME(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 9
	if v, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit"))); err == nil && v >= 1 && v <= 15 {
		limit = v
	}
	userID := userIDFromContext(r.Context())
	known, _ := s.getUserKnown(r.Context(), userID)

	cands := s.engine.IMECandidates(q, known, limit)
	if cands == nil {
		cands = []dictionary.IMECandidate{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"query":      q,
		"candidates": cands,
	})
}

func (s *Server) normalizeExamples(examples []supabase.ExampleSentence) []supabase.ExampleSentence {
	if s.engine == nil || len(examples) == 0 {
		return examples
	}
	for i := range examples {
		examples[i].ChineseText = s.engine.ToSimplified(examples[i].ChineseText)
	}
	return examples
}

func (s *Server) normalizeStudyCardSentences(card *supabase.StudyCard) {
	if s.engine == nil || card == nil {
		return
	}
	if card.Sentence != nil {
		card.Sentence.ChineseText = s.engine.ToSimplified(card.Sentence.ChineseText)
	}
	card.Examples = s.normalizeExamples(card.Examples)
}
