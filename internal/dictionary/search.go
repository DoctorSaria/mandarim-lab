package dictionary

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// SearchQuery specifies multi-key criteria for desktop Pleco-style lookup.
type SearchQuery struct {
	Text     string `json:"q"`
	Radical  string `json:"radical,omitempty"`
	Strokes  int    `json:"strokes,omitempty"`
	HSKLevel int    `json:"hsk,omitempty"`      // 0=todos, 1..7=HSK, -1=fora do HSK
	Register string `json:"register,omitempty"` // ""|"non_hsk"|"slang"|"internet"|"vulgar"|"archaic"|"idiom"|"dialect"|"typo_variant"|"loanword"|"proper_noun"
	UnseenOnly bool   `json:"unseen,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// SearchHit represents one ranked Hanzi, curated HSK vocab, or CC-CEDICT dictionary hit.
type SearchHit struct {
	Kind           string         `json:"kind"` // "hanzi" | "vocab" | "cedict"
	Literal        string         `json:"literal,omitempty"`
	Simplified     string         `json:"simplified"`
	Traditional    string         `json:"traditional,omitempty"`
	Pinyin         string         `json:"pinyin"`
	PinyinNumbered string         `json:"pinyin_numbered,omitempty"`
	Syllables      []SyllableTone `json:"syllables,omitempty"`
	MeaningsEN     []string       `json:"meanings_en,omitempty"`
	MeaningsPT     []string       `json:"meanings_pt,omitempty"`
	PoS            []PoSTag       `json:"pos,omitempty"`
	Radical        string         `json:"radical,omitempty"`
	StrokeCount    int16          `json:"stroke_count,omitempty"`
	Decomposition  string         `json:"decomposition,omitempty"`
	HSKLevelMin       int16          `json:"hsk_level_min,omitempty"`
	Registers         []string       `json:"registers,omitempty"`
	RegisterLabels    []RegisterMeta `json:"register_labels,omitempty"`
	PrimaryBadge      string         `json:"primary_badge,omitempty"`
	PrimaryBadgeClass string         `json:"primary_badge_class,omitempty"`
	LexMeta           *LexMeta       `json:"lex_meta,omitempty"`
	NotePT            string         `json:"note_pt,omitempty"`
	RefStandard       string         `json:"ref_standard,omitempty"`
	AudioURL       string         `json:"audio_url,omitempty"`
	CardStatus     string         `json:"card_status"`
	Score          int            `json:"-"`
}

// StripPinyinTonesAndSpaces normalizes Pinyin for tone-insensitive, space-insensitive search.
func StripPinyinTonesAndSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	norm := strings.NewReplacer("u:", "u", "U:", "u", "v", "u", "V", "u", "ü", "u", "Ü", "u").Replace(s)
	for _, r := range strings.ToLower(norm) {
		if info, ok := markToBaseTone[r]; ok {
			lr := unicode.ToLower(info.base)
			if lr == 'ü' {
				lr = 'u'
			}
			b.WriteRune(lr)
			continue
		}
		if r >= 'a' && r <= 'z' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Search performs a multi-key search across Hanzi, HSK vocabulary, and CC-CEDICT in RAM.
func (e *Engine) Search(q SearchQuery, known *UserKnownSnapshot) []SearchHit {
	limit := q.Limit
	if limit <= 0 {
		limit = 30
	} else if limit > 100 {
		limit = 100
	}

	rawQ := strings.TrimSpace(q.Text)
	rawRad := strings.TrimSpace(q.Radical)
	regFilter := NormalizeRegisterFilter(q.Register)
	nonHSKOnly := q.HSKLevel == -1 || regFilter == RegNonHSK
	if regFilter == RegNonHSK {
		regFilter = ""
	}
	qLower := strings.ToLower(rawQ)
	qPinyin := StripPinyinTonesAndSpaces(rawQ)
	hasCJKQuery := len(domain.ExtractHanziRunes(rawQ)) > 0
	isPinyinQuery := !hasCJKQuery && qPinyin != "" && len(rawQ) <= 32

	e.mu.RLock()
	defer e.mu.RUnlock()

	searchQ := rawQ
	if hasCJKQuery {
		if variant := e.analyzeScriptVariantLocked(rawQ); variant.Kind != VariantNone && variant.Simplified != "" {
			searchQ = variant.Simplified
		}
	}

	var hits []SearchHit

	// 1. Radical / Stroke-count structural search over Hanzi
	if rawRad != "" || q.Strokes > 0 {
		for _, h := range e.hanziByLit {
			if rawRad != "" && h.Radical != rawRad {
				continue
			}
			if q.Strokes > 0 && int(h.StrokeCount) != q.Strokes {
				continue
			}
			if nonHSKOnly && h.HSKLevelMin > 0 {
				continue
			}
			if q.HSKLevel > 0 && int(h.HSKLevelMin) != q.HSKLevel {
				continue
			}
			score := 700
			if rawQ != "" {
				s := scoreHanziMatch(h, searchQ, qLower, qPinyin, isPinyinQuery)
				if s == 0 && searchQ != rawQ {
					s = scoreHanziMatch(h, rawQ, qLower, qPinyin, isPinyinQuery)
				}
				if s == 0 {
					continue
				}
				score = s
			}
			hits = append(hits, e.hanziToHitLocked(h, known, score))
		}
		if q.UnseenOnly {
			filtered := hits[:0]
			for _, h := range hits {
				if h.CardStatus == "" || h.CardStatus == "none" {
					filtered = append(filtered, h)
				}
			}
			hits = filtered
		}
		return sortAndTrimHits(hits, limit)
	}

	if rawQ == "" && q.HSKLevel == 0 && regFilter == "" {
		return nil
	}

	// 2. Single Hanzi / Character search (skip when filtering by a specific register category)
	if regFilter == "" {
		for _, h := range e.hanziByLit {
			if nonHSKOnly && h.HSKLevelMin > 0 {
				continue
			}
			if q.HSKLevel > 0 && int(h.HSKLevelMin) != q.HSKLevel {
				continue
			}
			score := 500
			if nonHSKOnly && rawQ == "" {
				continue
			}
			if rawQ != "" {
				score = scoreHanziMatch(h, searchQ, qLower, qPinyin, isPinyinQuery)
				if score == 0 && searchQ != rawQ {
					score = scoreHanziMatch(h, rawQ, qLower, qPinyin, isPinyinQuery)
				}
				if score == 0 {
					continue
				}
			}
			hits = append(hits, e.hanziToHitLocked(h, known, score))
		}
	}

	// 3. Curated Vocab Items (kept intact; enriched with complementary register tags/notes)
	if !nonHSKOnly {
		seenVocab := make(map[string]struct{}, 128)
		for _, list := range e.vocabBySurface {
			for _, v := range list {
				if _, dup := seenVocab[v.ID]; dup {
					continue
				}
				seenVocab[v.ID] = struct{}{}
				if q.HSKLevel > 0 && int(v.HSKLevelMin) != q.HSKLevel {
					continue
				}
				regs, notePT, refStd, extraPT, meta := e.surfaceRegistersAndNotesLocked(v.Simplified, e.cedictBySurface[v.Simplified])
				if regFilter != "" && !hasRegister(regs, regFilter) {
					continue
				}
				score := 600
				if rawQ != "" {
					score = scoreVocabMatch(v, searchQ, qLower, qPinyin, isPinyinQuery)
					if score == 0 && searchQ != rawQ {
						score = scoreVocabMatch(v, rawQ, qLower, qPinyin, isPinyinQuery)
					}
					if score == 0 && len(extraPT) > 0 {
						score = scoreMeaningLists(qLower, extraPT, nil)
					}
					if score == 0 && meta != nil && len(meta.AltSensePT) > 0 {
						score = scoreMeaningLists(qLower, meta.AltSensePT, meta.AltSenseEN)
					}
					if score == 0 {
						continue
					}
				}
				hit := vocabToHit(v, known, score)
				if len(regs) > 0 {
					hit.Registers = regs
					hit.RegisterLabels = DescribeRegisters(regs)
				}
				if meta != nil {
					hit.LexMeta = meta
				}
				hit.PrimaryBadge, hit.PrimaryBadgeClass = FormatPrimaryBadge(regs, meta)
				hit.NotePT = notePT
				hit.RefStandard = refStd
				if len(extraPT) > 0 {
					hit.MeaningsPT = appendUniqueStrings(hit.MeaningsPT, extraPT...)
				}
				hits = append(hits, hit)
			}
		}
	}

	// 4. CC-CEDICT + curated extra lexicon (shown on text query, "Fora do HSK", or register filter)
	if q.HSKLevel <= 0 && (rawQ != "" || nonHSKOnly || regFilter != "") {
		seenCedict := make(map[string]struct{}, 256)
		for _, list := range e.cedictBySurface {
			for _, c := range list {
				key := c.Simplified + "|" + c.Traditional + "|" + c.PinyinNumbered
				if _, dup := seenCedict[key]; dup {
					continue
				}
				seenCedict[key] = struct{}{}
				_, isHSK := e.hskSurfaceSet[c.Simplified]
				// Never duplicate HSK entries in non-HSK or unfiltered searches; HSK items carry complementary tags.
				if isHSK && (nonHSKOnly || regFilter != "" || q.HSKLevel == 0) {
					continue
				}
				if regFilter != "" && !hasRegister(c.Registers, regFilter) {
					continue
				}
				// Default browse lists show Layer 0 + 1 only; Layer 2 (Archive/Dated) appears via "dated" chip or direct search.
				if rawQ == "" && regFilter != RegDated && hasRegister(c.Registers, RegDated) {
					continue
				}
				score := 560
				var meta *LexMeta
				if ex, ok := e.extraBySurface[c.Simplified]; ok {
					meta = lexMetaFromExtra(&ex)
				}
				if rawQ == "" {
					// Prioritize Layer 0 (essential) then Layer 1 (niche) when browsing!
					if meta != nil {
						score = 760 - (meta.Layer * 40)
						if len(c.Definitions) > 0 {
							score += 10
						}
					} else if len(c.Registers) > 0 {
						score = 590
					}
				} else {
					score = scoreCedictMatch(c, searchQ, qLower, qPinyin, isPinyinQuery)
					if score == 0 && searchQ != rawQ {
						score = scoreCedictMatch(c, rawQ, qLower, qPinyin, isPinyinQuery)
					}
					if score == 0 && c.RefStandard != "" && strings.Contains(strings.ToLower(c.RefStandard), qLower) {
						score = 660
					}
					if score == 0 && c.NotePT != "" && strings.Contains(strings.ToLower(c.NotePT), qLower) {
						score = 520
					}
					if score == 0 {
						continue
					}
				}
				hit := cedictToHit(c, known, score)
				if meta != nil {
					hit.LexMeta = meta
				}
				hit.PrimaryBadge, hit.PrimaryBadgeClass = FormatPrimaryBadge(c.Registers, meta)
				if ex, ok := e.extraBySurface[c.Simplified]; ok && len(ex.MeaningsPT) > 0 && len(ex.AltSensePT) == 0 {
					hit.MeaningsPT = appendUniqueStrings(hit.MeaningsPT, ex.MeaningsPT...)
				}
				hits = append(hits, hit)
			}
		}
	}

	if q.UnseenOnly {
		filtered := hits[:0]
		for _, h := range hits {
			if h.CardStatus == "" || h.CardStatus == "none" {
				filtered = append(filtered, h)
			}
		}
		hits = filtered
	}
	return sortAndTrimHits(hits, limit)
}

// FindWordsContainingHanzi finds multi-character words containing literal, prioritizing curated HSK items.
func (e *Engine) FindWordsContainingHanzi(literal string, known *UserKnownSnapshot, limit int) []SearchHit {
	lit := strings.TrimSpace(literal)
	if lit == "" {
		return nil
	}
	if limit <= 0 {
		limit = 20
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	seenSurf := make(map[string]struct{}, limit*2)
	var hits []SearchHit

	seenVocab := make(map[string]struct{}, 64)
	for _, list := range e.vocabBySurface {
		for _, v := range list {
			if _, dup := seenVocab[v.ID]; dup {
				continue
			}
			seenVocab[v.ID] = struct{}{}
			if utf8.RuneCountInString(v.Simplified) <= 1 || !strings.Contains(v.Simplified, lit) {
				continue
			}
			score := 800
			if strings.HasPrefix(v.Simplified, lit) {
				score += 40
			}
			seenSurf[v.Simplified] = struct{}{}
			hits = append(hits, vocabToHit(v, known, score))
		}
	}

	for _, list := range e.cedictBySurface {
		for _, c := range list {
			if utf8.RuneCountInString(c.Simplified) <= 1 || !strings.Contains(c.Simplified, lit) {
				continue
			}
			if _, dup := seenSurf[c.Simplified]; dup {
				continue
			}
			seenSurf[c.Simplified] = struct{}{}
			score := 500
			if strings.HasPrefix(c.Simplified, lit) {
				score += 30
			}
			hits = append(hits, cedictToHit(c, known, score))
		}
	}

	return sortAndTrimHits(hits, limit)
}

// SampleToneConfusables picks Hanzi sharing the same toneless base syllable for audio/tone quizzes.
func (e *Engine) SampleToneConfusables(literal string, limit int) []domain.Hanzi {
	lit := strings.TrimSpace(literal)
	if lit == "" || limit <= 0 {
		return nil
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	target, ok := e.lookupHanziLocked(lit)
	if !ok || len(target.PinyinReadings) == 0 {
		return nil
	}
	baseTarget := StripPinyinTonesAndSpaces(target.PinyinReadings[0])
	if baseTarget == "" {
		return nil
	}
	targetSylls := SplitSyllablesWithTones(target.PinyinReadings[0], "")
	targetTone := 0
	if len(targetSylls) > 0 {
		targetTone = targetSylls[0].Tone
	}

	type scored struct {
		h     domain.Hanzi
		score int
	}
	var cands []scored
	for _, h := range e.hanziByLit {
		if h.Literal == target.Literal || len(h.PinyinReadings) == 0 {
			continue
		}
		if StripPinyinTonesAndSpaces(h.PinyinReadings[0]) != baseTarget {
			continue
		}
		sc := 100
		sylls := SplitSyllablesWithTones(h.PinyinReadings[0], "")
		if len(sylls) > 0 && targetTone > 0 && sylls[0].Tone != targetTone {
			sc += 80
		}
		if h.HSKLevelMin > 0 {
			sc += int(10 - h.HSKLevelMin)
		}
		if h.IsStandaloneWord {
			sc += 20
		}
		cands = append(cands, scored{h: h, score: sc})
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].h.Literal < cands[j].h.Literal
	})
	if len(cands) > limit {
		cands = cands[:limit]
	}
	out := make([]domain.Hanzi, len(cands))
	for i, c := range cands {
		out[i] = c.h
	}
	return out
}

func scoreHanziMatch(h domain.Hanzi, rawQ, qLower, qPinyin string, isPinyinQuery bool) int {
	if h.Literal == rawQ || (h.Traditional != "" && h.Traditional == rawQ) {
		return 950
	}
	best := 0
	if isPinyinQuery && qPinyin != "" {
		for idx, py := range h.PinyinReadings {
			base := StripPinyinTonesAndSpaces(py)
			if base == qPinyin {
				sc := 720
				if idx == 0 {
					sc = 780
				}
				if sc > best {
					best = sc
				}
			} else if strings.HasPrefix(base, qPinyin) && 620 > best {
				best = 620
			}
		}
	}
	if s := scoreMeaningLists(qLower, h.MeaningsPT, h.MeaningsEN); s > 0 && s-40 > best {
		best = s - 40
	}
	return best
}

func scoreVocabMatch(v domain.VocabItem, rawQ, qLower, qPinyin string, isPinyinQuery bool) int {
	if v.Simplified == rawQ || v.Traditional == rawQ {
		return 1000
	}
	if strings.HasPrefix(v.Simplified, rawQ) || strings.HasPrefix(v.Traditional, rawQ) {
		return 880
	}
	if strings.Contains(v.Simplified, rawQ) || strings.Contains(v.Traditional, rawQ) {
		return 760
	}
	best := 0
	if isPinyinQuery && qPinyin != "" {
		base := StripPinyinTonesAndSpaces(v.Pinyin)
		if base == "" && v.PinyinNumbered != "" {
			base = StripPinyinTonesAndSpaces(v.PinyinNumbered)
		}
		if base == qPinyin {
			best = 840
		} else if strings.HasPrefix(base, qPinyin) {
			best = 670
		}
	}
	if s := scoreMeaningLists(qLower, v.MeaningsPT, v.MeaningsEN); s > best {
		best = s
	}
	return best
}

func scoreCedictMatch(c domain.CedictEntry, rawQ, qLower, qPinyin string, isPinyinQuery bool) int {
	if c.Simplified == rawQ || c.Traditional == rawQ {
		return 850
	}
	if strings.HasPrefix(c.Simplified, rawQ) || strings.HasPrefix(c.Traditional, rawQ) {
		return 740
	}
	if strings.Contains(c.Simplified, rawQ) || strings.Contains(c.Traditional, rawQ) {
		return 640
	}
	best := 0
	if isPinyinQuery && qPinyin != "" {
		base := StripPinyinTonesAndSpaces(c.PinyinMarks)
		if base == qPinyin {
			best = 710
		} else if strings.HasPrefix(base, qPinyin) {
			best = 570
		}
	}
	if s := scoreMeaningLists(qLower, nil, c.Definitions); s > 0 && s-100 > best {
		best = s - 100
	}
	return best
}

func scoreMeaningLists(qLower string, pt, en []string) int {
	if qLower == "" {
		return 0
	}
	for _, lists := range [][]string{pt, en} {
		for _, m := range lists {
			ml := strings.ToLower(strings.TrimSpace(m))
			if ml == "" {
				continue
			}
			if ml == qLower {
				return 750
			}
			if strings.HasPrefix(ml, qLower) {
				return 650
			}
			if strings.Contains(ml, qLower) {
				return 540
			}
		}
	}
	return 0
}

func (e *Engine) hanziToHitLocked(h domain.Hanzi, known *UserKnownSnapshot, score int) SearchHit {
	py := ""
	if len(h.PinyinReadings) > 0 {
		py = h.PinyinReadings[0]
	}
	trad := h.Traditional
	if trad == "" {
		trad = h.Literal
	}
	st := "none"
	if known != nil {
		if cs, ok := known.Hanzi[h.Literal]; ok {
			st = string(cs.State)
		}
	}
	return SearchHit{
		Kind:          "hanzi",
		Literal:       h.Literal,
		Simplified:    h.Literal,
		Traditional:   trad,
		Pinyin:        py,
		Syllables:     SplitSyllablesWithTones(py, ""),
		MeaningsEN:    h.MeaningsEN,
		MeaningsPT:    h.MeaningsPT,
		PoS:           DescribePoS(h.PoSTags),
		Radical:       h.Radical,
		StrokeCount:   h.StrokeCount,
		Decomposition: h.Decomposition,
		HSKLevelMin:   h.HSKLevelMin,
		AudioURL:      AudioURLFromKey(h.AudioStorageKey),
		CardStatus:    st,
		Score:         score,
	}
}

func vocabToHit(v domain.VocabItem, known *UserKnownSnapshot, score int) SearchHit {
	st := "none"
	if known != nil {
		if cs, ok := known.VocabByID[v.ID]; ok {
			st = string(cs.State)
		} else if cs, ok := known.VocabBySimplified[v.Simplified]; ok {
			st = string(cs.State)
		}
	}
	return SearchHit{
		Kind:           "vocab",
		Simplified:     v.Simplified,
		Traditional:    v.Traditional,
		Pinyin:         v.Pinyin,
		PinyinNumbered: v.PinyinNumbered,
		Syllables:      SplitSyllablesWithTones(v.Pinyin, v.PinyinNumbered),
		MeaningsEN:     v.MeaningsEN,
		MeaningsPT:     v.MeaningsPT,
		PoS:            DescribePoS(v.PoSTags),
		HSKLevelMin:    v.HSKLevelMin,
		AudioURL:       AudioURLFromKey(v.AudioStorageKey),
		CardStatus:     st,
		Score:          score,
	}
}

func cedictToHit(c domain.CedictEntry, known *UserKnownSnapshot, score int) SearchHit {
	st := "none"
	if known != nil {
		if cs, ok := known.VocabBySimplified[c.Simplified]; ok {
			st = string(cs.State)
		}
	}
	return SearchHit{
		Kind:           "cedict",
		Simplified:     c.Simplified,
		Traditional:    c.Traditional,
		Pinyin:         c.PinyinMarks,
		PinyinNumbered: c.PinyinNumbered,
		Syllables:      SplitSyllablesWithTones(c.PinyinMarks, c.PinyinNumbered),
		MeaningsEN:     c.Definitions,
		PoS:            DescribePoS(c.PoSTags),
		Registers:      c.Registers,
		RegisterLabels: DescribeRegisters(c.Registers),
		NotePT:         c.NotePT,
		RefStandard:    c.RefStandard,
		CardStatus:     st,
		Score:          score,
	}
}

func sortAndTrimHits(hits []SearchHit, limit int) []SearchHit {
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		hi, hj := hits[i].HSKLevelMin, hits[j].HSKLevelMin
		if hi == 0 {
			hi = 99
		}
		if hj == 0 {
			hj = 99
		}
		if hi != hj {
			return hi < hj
		}
		li, lj := utf8.RuneCountInString(hits[i].Simplified), utf8.RuneCountInString(hits[j].Simplified)
		if li != lj {
			return li < lj
		}
		return hits[i].Simplified < hits[j].Simplified
	})
	if len(hits) > limit {
		return hits[:limit]
	}
	return hits
}
