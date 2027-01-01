package dictionary

import (
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// CardSummary is a lightweight FSRS card snapshot kept in RAM per user.
type CardSummary struct {
	CardID    string           `json:"card_id"`
	State     domain.FSRSState `json:"state"`
	Reps      int32            `json:"reps"`
	Lapses    int32            `json:"lapses,omitempty"`
	Stability float64          `json:"stability"`
}

// UserKnownSnapshot stores the user's active Hanzi/Vocab cards and Hanzi-First gate settings.
type UserKnownSnapshot struct {
	Hanzi                 map[string]CardSummary `json:"hanzi"`
	VocabBySimplified     map[string]CardSummary `json:"vocab"`
	VocabByID             map[string]CardSummary `json:"-"`
	EnforceHanziFirstGate bool                   `json:"enforce_hanzi_first_gate"`
	HanziUnlockMinStab    float64                `json:"hanzi_unlock_min_stability"`
}

// ConfusableHint warns about a visually or phonetically similar Hanzi.
type ConfusableHint struct {
	Literal      string `json:"literal"`
	Pinyin       string `json:"pinyin,omitempty"`
	Meaning      string `json:"meaning,omitempty"`
	Radical      string `json:"radical,omitempty"`
	Kind         string `json:"kind,omitempty"`
	NotePT       string `json:"note_pt,omitempty"`
	IsUserLogged bool   `json:"is_user_logged,omitempty"`
}

// HanziLayer represents Layer 1 (individual character) in the 3-layer analysis payload.
type HanziLayer struct {
	Literal          string           `json:"literal"`
	Traditional      string           `json:"traditional,omitempty"`
	PinyinReadings   []string         `json:"pinyin_readings"`
	ZhuyinReadings   []string         `json:"zhuyin_readings,omitempty"`
	MeaningsEN       []string         `json:"meanings_en"`
	MeaningsPT       []string         `json:"meanings_pt,omitempty"`
	Radical          string           `json:"radical,omitempty"`
	StrokeCount      int16            `json:"stroke_count,omitempty"`
	Decomposition    string           `json:"decomposition,omitempty"`
	HSKLevelMin      int16            `json:"hsk_level_min,omitempty"`
	FreqRank         int              `json:"freq_rank,omitempty"`
	FreqSharePct     float64          `json:"freq_share_pct,omitempty"`
	AudioURL         string           `json:"audio_url,omitempty"`
	IsStandaloneWord bool             `json:"is_standalone_word"`
	IsHovered        bool             `json:"is_hovered"`
	CardStatus       string           `json:"card_status"`
	CardID           string           `json:"card_id,omitempty"`
	Reps             int32            `json:"reps,omitempty"`
	Lapses           int32            `json:"lapses,omitempty"`
	Stability        float64          `json:"stability,omitempty"`
	Confusables      []ConfusableHint `json:"confusables,omitempty"`
}

// AlternateReading represents secondary dictionary readings for the same surface form.
type AlternateReading struct {
	Traditional string         `json:"traditional"`
	Pinyin      string         `json:"pinyin"`
	Syllables   []SyllableTone `json:"syllables"`
	MeaningsEN  []string       `json:"meanings_en"`
	PoS         []PoSTag       `json:"pos,omitempty"`
	Source      string         `json:"source"`
}

// WordLayer represents Layer 2 (segmented word) in the 3-layer analysis payload.
type WordLayer struct {
	VocabID           string             `json:"vocab_id,omitempty"`
	Simplified        string             `json:"simplified"`
	Traditional       string             `json:"traditional"`
	Pinyin            string             `json:"pinyin"`
	PinyinNumbered    string             `json:"pinyin_numbered,omitempty"`
	Syllables         []SyllableTone     `json:"syllables"`
	Zhuyin            string             `json:"zhuyin,omitempty"`
	MeaningsEN        []string           `json:"meanings_en"`
	MeaningsPT        []string           `json:"meanings_pt,omitempty"`
	HSKLevelMin       int16              `json:"hsk_level_min,omitempty"`
	HSKLevels         []int16            `json:"hsk_levels,omitempty"`
	Registers         []string           `json:"registers,omitempty"`
	RegisterLabels    []RegisterMeta     `json:"register_labels,omitempty"`
	PrimaryBadge      string             `json:"primary_badge,omitempty"`
	PrimaryBadgeClass string             `json:"primary_badge_class,omitempty"`
	LexMeta           *LexMeta           `json:"lex_meta,omitempty"`
	NotePT            string             `json:"note_pt,omitempty"`
	RefStandard       string             `json:"ref_standard,omitempty"`
	FreqRank          int                `json:"freq_rank,omitempty"`
	FreqSharePct      float64            `json:"freq_share_pct,omitempty"`
	AudioURL          string             `json:"audio_url,omitempty"`
	Source            string             `json:"source"`
	AlternateReadings []AlternateReading `json:"alternate_readings,omitempty"`
	CardStatus        string             `json:"card_status"`
	CardID            string             `json:"card_id,omitempty"`
	Lapses            int32              `json:"lapses,omitempty"`
	HanziGateReady    bool               `json:"hanzi_gate_ready"`
	MissingHanzi      []string           `json:"missing_hanzi,omitempty"`
}

// SegmentToken represents a segmented span of text with all 3 pedagogical layers.
type SegmentToken struct {
	StartRune int          `json:"start_rune"`
	EndRune   int          `json:"end_rune"`
	Text      string       `json:"text"`
	IsChinese bool         `json:"is_chinese"`
	Hanzi     []HanziLayer `json:"hanzi,omitempty"`
	Word      *WordLayer   `json:"word,omitempty"`
	PoS       []PoSTag     `json:"pos,omitempty"`
}

// AnalyzeResult is returned by POST /api/v1/analyze for hover lookup and sentence segmentation.
type AnalyzeResult struct {
	Text        string         `json:"text"`
	Cursor      int            `json:"cursor"`
	HoveredChar string         `json:"hovered_char,omitempty"`
	ActiveToken *SegmentToken  `json:"active_token,omitempty"`
	Tokens      []SegmentToken `json:"tokens"`
}

// EngineStats summarizes the in-memory lexical index sizes.
type EngineStats struct {
	HanziCount   int `json:"hanzi"`
	VocabCount   int `json:"vocab"`
	CedictCount  int `json:"cedict"`
	IndexedTerms int `json:"indexed_terms"`
}

type trieNode struct {
	children map[rune]*trieNode
	isWord   bool
}

// Engine holds the in-memory Trie and lexical lookup maps for sub-millisecond segmentation.
type Engine struct {
	mu               sync.RWMutex
	root             *trieNode
	hanziByLit       map[string]domain.Hanzi
	hanziByTrad      map[string]domain.Hanzi
	vocabBySurface      map[string][]domain.VocabItem
	cedictBySurface     map[string][]domain.CedictEntry
	extraBySurface      map[string]ExtraLexiconEntry
	hskSurfaceSet       map[string]struct{}
	regCountsNonHSK     []RegisterCount
	nonHSKTotal         int
	confusablesByLit    map[string][]ConfusableHint
	tradPhraseMap    map[string]string
	tradMaxLen       int
	tradCharMap      map[rune]rune
	imeByPinyin      map[string][]imeRecord
	imeKeys          []string
	vocabTotal       int
	cedictTotal      int
	indexedTerms     int
}

// NewEngine builds the in-memory Trie and lookup tables from Hanzi, VocabItem, and CedictEntry slices.
func NewEngine(hanzi []domain.Hanzi, vocabs []domain.VocabItem, cedict []domain.CedictEntry) *Engine {
	e := &Engine{
		root:             &trieNode{},
		hanziByLit:       make(map[string]domain.Hanzi, len(hanzi)),
		hanziByTrad:      make(map[string]domain.Hanzi, len(hanzi)/2),
		vocabBySurface:   make(map[string][]domain.VocabItem, len(vocabs)*2),
		cedictBySurface:  make(map[string][]domain.CedictEntry, len(cedict)*2),
		extraBySurface:   make(map[string]ExtraLexiconEntry, 256),
		hskSurfaceSet:    make(map[string]struct{}, len(vocabs)*2),
		confusablesByLit: make(map[string][]ConfusableHint, 256),
		vocabTotal:       len(vocabs),
		cedictTotal:      len(cedict),
	}

	for _, h := range hanzi {
		e.hanziByLit[h.Literal] = h
		if h.Traditional != "" && h.Traditional != h.Literal {
			if _, exists := e.hanziByTrad[h.Traditional]; !exists {
				e.hanziByTrad[h.Traditional] = h
			}
		}
	}

	for _, v := range vocabs {
		if v.Simplified != "" {
			e.vocabBySurface[v.Simplified] = append(e.vocabBySurface[v.Simplified], v)
			e.insertTrieLocked(v.Simplified)
			if v.HSKLevelMin > 0 {
				e.hskSurfaceSet[v.Simplified] = struct{}{}
			}
		}
		if v.Traditional != "" && v.Traditional != v.Simplified {
			e.vocabBySurface[v.Traditional] = append(e.vocabBySurface[v.Traditional], v)
			e.insertTrieLocked(v.Traditional)
			if v.HSKLevelMin > 0 {
				e.hskSurfaceSet[v.Traditional] = struct{}{}
			}
		}
	}

	for surface, list := range e.vocabBySurface {
		sort.SliceStable(list, func(i, j int) bool {
			hi, hj := list[i].HSKLevelMin, list[j].HSKLevelMin
			if hi == 0 {
				hi = 99
			}
			if hj == 0 {
				hj = 99
			}
			if hi != hj {
				return hi < hj
			}
			return list[i].ID < list[j].ID
		})
		e.vocabBySurface[surface] = list
	}

	for _, c := range cedict {
		if len(c.Registers) == 0 {
			c.Registers = ClassifyCedictRegisters(c)
		}
		if c.Simplified != "" {
			e.cedictBySurface[c.Simplified] = append(e.cedictBySurface[c.Simplified], c)
			e.insertTrieLocked(c.Simplified)
		}
		if c.Traditional != "" && c.Traditional != c.Simplified {
			e.cedictBySurface[c.Traditional] = append(e.cedictBySurface[c.Traditional], c)
			e.insertTrieLocked(c.Traditional)
		}
	}

	e.mergeExtraLexiconLocked(LoadExtraLexicon())
	e.computeRegisterCountsLocked()
	e.seedCuratedConfusablesLocked()
	e.buildTradToSimpLocked(hanzi, vocabs, cedict)
	e.buildIMEIndexLocked(hanzi, vocabs, cedict)
	return e
}

func (e *Engine) mergeExtraLexiconLocked(entries []ExtraLexiconEntry) {
	for _, ex := range entries {
		simp := strings.TrimSpace(ex.Simplified)
		if simp == "" {
			continue
		}
		trad := strings.TrimSpace(ex.Traditional)
		if trad == "" {
			trad = simp
		}
		ex.Simplified = simp
		ex.Traditional = trad
		e.extraBySurface[simp] = ex
		if trad != simp {
			e.extraBySurface[trad] = ex
		}

		// Always enrich matching CC-CEDICT entries in place so we never create duplicates.
		existing := e.cedictBySurface[simp]
		if len(existing) > 0 {
			for i := range existing {
				existing[i].Registers = appendUniqueStrings(existing[i].Registers, ex.Registers...)
				if ex.NotePT != "" && existing[i].NotePT == "" {
					existing[i].NotePT = ex.NotePT
				}
				if ex.RefStandard != "" && existing[i].RefStandard == "" {
					existing[i].RefStandard = ex.RefStandard
				}
				if len(ex.MeaningsEN) > 0 {
					existing[i].Definitions = appendUniqueStrings(existing[i].Definitions, ex.MeaningsEN...)
				}
			}
			e.cedictBySurface[simp] = existing
			continue
		}

		// Keep HSK words solely in vocabBySurface (enriched via extraBySurface).
		if _, isHSK := e.hskSurfaceSet[simp]; isHSK {
			continue
		}

		// Insert brand-new non-HSK supplementary term into cedictBySurface + Trie.
		defs := append([]string(nil), ex.MeaningsPT...)
		defs = appendUniqueStrings(defs, ex.MeaningsEN...)
		newEntry := domain.CedictEntry{
			Simplified:     simp,
			Traditional:    trad,
			PinyinNumbered: ex.PinyinNumbered,
			PinyinMarks:    ex.Pinyin,
			Definitions:    defs,
			Registers:      append([]string(nil), ex.Registers...),
			NotePT:         ex.NotePT,
			RefStandard:    ex.RefStandard,
		}
		if len(newEntry.PinyinMarks) == 0 && newEntry.PinyinNumbered != "" {
			newEntry.PinyinMarks = NumberedToMarks(newEntry.PinyinNumbered)
		}
		e.cedictBySurface[simp] = append(e.cedictBySurface[simp], newEntry)
		e.insertTrieLocked(simp)
		if trad != simp {
			e.cedictBySurface[trad] = append(e.cedictBySurface[trad], newEntry)
			e.insertTrieLocked(trad)
		}
		e.cedictTotal++
	}
}

func (e *Engine) computeRegisterCountsLocked() {
	counts := make(map[string]int, len(orderedRegisterMeta))
	seen := make(map[string]struct{}, e.cedictTotal)
	nonHSK := 0
	for _, list := range e.cedictBySurface {
		for _, c := range list {
			key := c.Simplified + "|" + c.Traditional + "|" + c.PinyinNumbered
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			if _, isHSK := e.hskSurfaceSet[c.Simplified]; isHSK {
				continue
			}
			// Keep default "non_hsk" total focused on Layer 0+1; "dated" counts Archive entries separately.
			isDated := hasRegister(c.Registers, RegDated)
			if !isDated {
				nonHSK++
			}
			for _, reg := range c.Registers {
				counts[reg]++
			}
		}
	}
	e.nonHSKTotal = nonHSK
	out := make([]RegisterCount, 0, len(orderedRegisterMeta))
	for _, meta := range orderedRegisterMeta {
		out = append(out, RegisterCount{
			RegisterMeta: meta,
			Count:        counts[meta.Key],
		})
	}
	e.regCountsNonHSK = out
}

// RegisterCounts returns cached counts of non-HSK entries per register category.
func (e *Engine) RegisterCounts() ([]RegisterCount, int) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]RegisterCount, len(e.regCountsNonHSK))
	copy(out, e.regCountsNonHSK)
	return out, e.nonHSKTotal
}

func (e *Engine) surfaceRegistersAndNotesLocked(surface string, cedicts []domain.CedictEntry) ([]string, string, string, []string, *LexMeta) {
	var regs []string
	var notePT, refStd string
	var extraPT []string
	var meta *LexMeta
	if ex, ok := e.extraBySurface[surface]; ok {
		regs = appendUniqueStrings(regs, ex.Registers...)
		notePT = ex.NotePT
		refStd = ex.RefStandard
		meta = lexMetaFromExtra(&ex)
		// Keep HSK main meaning clean when a separate clickable AltSense is provided!
		if len(ex.AltSensePT) == 0 {
			extraPT = appendUniqueStrings(extraPT, ex.MeaningsPT...)
		}
	}
	for _, c := range cedicts {
		regs = appendUniqueStrings(regs, c.Registers...)
		if notePT == "" && c.NotePT != "" {
			notePT = c.NotePT
		}
		if refStd == "" && c.RefStandard != "" {
			refStd = c.RefStandard
		}
	}
	return regs, notePT, refStd, extraPT, meta
}

func (e *Engine) seedCuratedConfusablesLocked() {
	addOne := func(a, b, kind, note string) {
		var pin, mean, rad string
		if hb, ok := e.hanziByLit[b]; ok {
			if len(hb.PinyinReadings) > 0 {
				pin = hb.PinyinReadings[0]
			}
			if len(hb.MeaningsEN) > 0 {
				mean = hb.MeaningsEN[0]
			}
			rad = hb.Radical
		}
		e.confusablesByLit[a] = append(e.confusablesByLit[a], ConfusableHint{
			Literal: b,
			Pinyin:  pin,
			Meaning: mean,
			Radical: rad,
			Kind:    kind,
			NotePT:  note,
		})
	}
	for _, pair := range CuratedConfusables() {
		addOne(pair.A, pair.B, pair.Kind, pair.NotePT)
		addOne(pair.B, pair.A, pair.Kind, pair.NotePT)
	}
}

// SetConfusables replaces the in-memory confusables map (e.g. merged global + user confusions from PostgreSQL).
func (e *Engine) SetConfusables(m map[string][]ConfusableHint) {
	if m == nil {
		return
	}
	e.mu.Lock()
	e.confusablesByLit = m
	e.mu.Unlock()
}

// RegisterVocab adds or updates a mined vocabulary item in RAM without restarting the server.
func (e *Engine) RegisterVocab(v domain.VocabItem) {
	if v.Simplified == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	addSurface := func(surface string) {
		if surface == "" {
			return
		}
		list := e.vocabBySurface[surface]
		for i := range list {
			if list[i].Simplified == v.Simplified && list[i].Traditional == v.Traditional && list[i].Pinyin == v.Pinyin {
				list[i] = v
				e.vocabBySurface[surface] = list
				return
			}
		}
		e.vocabBySurface[surface] = append(list, v)
		e.insertTrieLocked(surface)
	}

	prevExists := false
	for _, ex := range e.vocabBySurface[v.Simplified] {
		if ex.Simplified == v.Simplified && ex.Traditional == v.Traditional && ex.Pinyin == v.Pinyin {
			prevExists = true
			break
		}
	}
	if !prevExists {
		e.vocabTotal++
	}

	addSurface(v.Simplified)
	if v.Traditional != "" && v.Traditional != v.Simplified {
		addSurface(v.Traditional)
		e.registerTradPhraseLocked(v.Traditional, v.Simplified)
	}
	e.registerVocabIMELocked(v)
}

// Stats returns counts of loaded lexical entries in memory.
func (e *Engine) Stats() EngineStats {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return EngineStats{
		HanziCount:   len(e.hanziByLit),
		VocabCount:   e.vocabTotal,
		CedictCount:  e.cedictTotal,
		IndexedTerms: e.indexedTerms,
	}
}

// LookupWord resolves a single surface string into its 3 pedagogical layers.
func (e *Engine) LookupWord(surface string, known *UserKnownSnapshot) (*WordLayer, []HanziLayer, []PoSTag, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.lookupWordLocked(surface, known)
}

// Segment splits text using Forward Maximum Matching over the dual-script Trie.
func (e *Engine) Segment(text string, known *UserKnownSnapshot) []SegmentToken {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.segmentLocked(text, known)
}

// Analyze segments text and highlights the token and specific Hanzi under cursorRune.
func (e *Engine) Analyze(text string, cursorRune int, known *UserKnownSnapshot) AnalyzeResult {
	runes := []rune(text)
	if len(runes) == 0 {
		return AnalyzeResult{Text: text, Cursor: 0, Tokens: []SegmentToken{}}
	}

	if cursorRune < 0 {
		cursorRune = 0
	}
	if cursorRune >= len(runes) {
		cursorRune = len(runes) - 1
	}

	e.mu.RLock()
	tokens := e.segmentLocked(text, known)
	e.mu.RUnlock()

	res := AnalyzeResult{
		Text:        text,
		Cursor:      cursorRune,
		HoveredChar: string(runes[cursorRune]),
		Tokens:      tokens,
	}

	for i := range tokens {
		tok := &tokens[i]
		if cursorRune >= tok.StartRune && cursorRune < tok.EndRune {
			if tok.IsChinese {
				hanziIdx := 0
				for rIdx := tok.StartRune; rIdx < tok.EndRune; rIdx++ {
					if domain.IsHanzi(runes[rIdx]) {
						if rIdx == cursorRune && hanziIdx < len(tok.Hanzi) {
							tok.Hanzi[hanziIdx].IsHovered = true
						}
						hanziIdx++
					}
				}
			}
			tokCopy := *tok
			res.ActiveToken = &tokCopy
			break
		}
	}

	return res
}

func (e *Engine) insertTrieLocked(term string) {
	cur := e.root
	for _, r := range term {
		if cur.children == nil {
			cur.children = make(map[rune]*trieNode, 4)
		}
		nxt, ok := cur.children[r]
		if !ok {
			nxt = &trieNode{}
			cur.children[r] = nxt
		}
		cur = nxt
	}
	if !cur.isWord {
		cur.isWord = true
		e.indexedTerms++
	}
}

func (e *Engine) segmentLocked(text string, known *UserKnownSnapshot) []SegmentToken {
	runes := []rune(text)
	tokens := make([]SegmentToken, 0, len(runes)/2+1)

	i := 0
	for i < len(runes) {
		if !domain.IsHanzi(runes[i]) {
			start := i
			for i < len(runes) && !domain.IsHanzi(runes[i]) {
				i++
			}
			tokens = append(tokens, SegmentToken{
				StartRune: start,
				EndRune:   i,
				Text:      string(runes[start:i]),
				IsChinese: false,
			})
			continue
		}

		// Forward Maximum Matching over Hanzi characters.
		cur := e.root
		bestEnd := 0
		for j := i; j < len(runes) && domain.IsHanzi(runes[j]); j++ {
			if cur.children == nil {
				break
			}
			nxt, ok := cur.children[runes[j]]
			if !ok {
				break
			}
			cur = nxt
			if cur.isWord {
				bestEnd = j + 1
			}
		}
		if bestEnd == 0 {
			bestEnd = i + 1
		}

		surface := string(runes[i:bestEnd])
		word, hanziLayers, posTags, _ := e.lookupWordLocked(surface, known)
		tokens = append(tokens, SegmentToken{
			StartRune: i,
			EndRune:   bestEnd,
			Text:      surface,
			IsChinese: true,
			Hanzi:     hanziLayers,
			Word:      word,
			PoS:       posTags,
		})
		i = bestEnd
	}

	return tokens
}

func (e *Engine) lookupWordLocked(surface string, known *UserKnownSnapshot) (*WordLayer, []HanziLayer, []PoSTag, bool) {
	vocabs := e.vocabBySurface[surface]
	cedicts := e.cedictBySurface[surface]

	var word *WordLayer
	var posTags []PoSTag
	found := false

	seenReading := make(map[string]struct{})
	addAlt := func(alt AlternateReading) {
		key := strings.ToLower(alt.Pinyin) + "|" + alt.Traditional
		if _, dup := seenReading[key]; dup {
			return
		}
		seenReading[key] = struct{}{}
		word.AlternateReadings = append(word.AlternateReadings, alt)
	}

	if len(vocabs) > 0 {
		primary := vocabs[0]
		found = true
		src := "hsk"
		if primary.HSKLevelMin == 0 {
			src = "vocab"
		}
		posTags = DescribePoS(primary.PoSTags)
		word = &WordLayer{
			VocabID:        primary.ID,
			Simplified:     primary.Simplified,
			Traditional:    primary.Traditional,
			Pinyin:         primary.Pinyin,
			PinyinNumbered: primary.PinyinNumbered,
			Syllables:      SplitSyllablesWithTones(primary.Pinyin, primary.PinyinNumbered),
			Zhuyin:         primary.Zhuyin,
			MeaningsEN:     primary.MeaningsEN,
			MeaningsPT:     primary.MeaningsPT,
			HSKLevelMin:    primary.HSKLevelMin,
			HSKLevels:      primary.HSKLevels,
			AudioURL:       AudioURLFromKey(primary.AudioStorageKey),
			Source:         src,
			CardStatus:     "none",
		}
		seenReading[strings.ToLower(primary.Pinyin)+"|"+primary.Traditional] = struct{}{}

		for _, v := range vocabs[1:] {
			vSrc := "hsk"
			if v.HSKLevelMin == 0 {
				vSrc = "vocab"
			}
			addAlt(AlternateReading{
				Traditional: v.Traditional,
				Pinyin:      v.Pinyin,
				Syllables:   SplitSyllablesWithTones(v.Pinyin, v.PinyinNumbered),
				MeaningsEN:  v.MeaningsEN,
				PoS:         DescribePoS(v.PoSTags),
				Source:      vSrc,
			})
		}
		for _, c := range cedicts {
			addAlt(AlternateReading{
				Traditional: c.Traditional,
				Pinyin:      c.PinyinMarks,
				Syllables:   SplitSyllablesWithTones(c.PinyinMarks, c.PinyinNumbered),
				MeaningsEN:  c.Definitions,
				PoS:         DescribePoS(c.PoSTags),
				Source:      "cedict",
			})
		}
	} else if len(cedicts) > 0 {
		primary := cedicts[0]
		found = true
		posTags = DescribePoS(primary.PoSTags)
		word = &WordLayer{
			Simplified:     primary.Simplified,
			Traditional:    primary.Traditional,
			Pinyin:         primary.PinyinMarks,
			PinyinNumbered: primary.PinyinNumbered,
			Syllables:      SplitSyllablesWithTones(primary.PinyinMarks, primary.PinyinNumbered),
			MeaningsEN:     primary.Definitions,
			Source:         "cedict",
			CardStatus:     "none",
		}
		seenReading[strings.ToLower(primary.PinyinMarks)+"|"+primary.Traditional] = struct{}{}
		for _, c := range cedicts[1:] {
			addAlt(AlternateReading{
				Traditional: c.Traditional,
				Pinyin:      c.PinyinMarks,
				Syllables:   SplitSyllablesWithTones(c.PinyinMarks, c.PinyinNumbered),
				MeaningsEN:  c.Definitions,
				PoS:         DescribePoS(c.PoSTags),
				Source:      "cedict",
			})
		}
	} else if utf8.RuneCountInString(surface) == 1 {
		if h, ok := e.lookupHanziLocked(surface); ok {
			found = true
			pinyin := ""
			if len(h.PinyinReadings) > 0 {
				pinyin = h.PinyinReadings[0]
			}
			zhuyin := ""
			if len(h.ZhuyinReadings) > 0 {
				zhuyin = h.ZhuyinReadings[0]
			}
			trad := h.Traditional
			if trad == "" {
				trad = h.Literal
			}
			posTags = DescribePoS(h.PoSTags)
			word = &WordLayer{
				Simplified:  h.Literal,
				Traditional: trad,
				Pinyin:      pinyin,
				Syllables:   SplitSyllablesWithTones(pinyin, ""),
				Zhuyin:      zhuyin,
				MeaningsEN:  h.MeaningsEN,
				MeaningsPT:  h.MeaningsPT,
				HSKLevelMin: h.HSKLevelMin,
				AudioURL:    AudioURLFromKey(h.AudioStorageKey),
				Source:      "hanzi",
				CardStatus:  "none",
			}
		}
	}

	if !found {
		if variant := e.analyzeScriptVariantLocked(surface); variant.Kind != VariantNone && variant.Simplified != surface {
			return e.lookupWordLocked(variant.Simplified, known)
		}
	}

	// Build Layer 1 (Hanzi constituents)
	hanziRunes := domain.ExtractHanziRunes(surface)
	hanziLayers := make([]HanziLayer, 0, len(hanziRunes))
	for _, r := range hanziRunes {
		lit := string(r)
		hl := HanziLayer{
			Literal:    lit,
			CardStatus: "none",
		}
		if h, ok := e.lookupHanziLocked(lit); ok {
			hl = HanziLayer{
				Literal:          h.Literal,
				Traditional:      h.Traditional,
				PinyinReadings:   h.PinyinReadings,
				ZhuyinReadings:   h.ZhuyinReadings,
				MeaningsEN:       h.MeaningsEN,
				MeaningsPT:       h.MeaningsPT,
				Radical:          h.Radical,
				StrokeCount:      h.StrokeCount,
				Decomposition:    h.Decomposition,
				HSKLevelMin:      h.HSKLevelMin,
				AudioURL:         AudioURLFromKey(h.AudioStorageKey),
				IsStandaloneWord: h.IsStandaloneWord,
				CardStatus:       "none",
				Confusables:      e.confusablesByLit[h.Literal],
			}
		} else {
			hl.Confusables = e.confusablesByLit[lit]
		}
		if known != nil {
			if cs, ok := known.Hanzi[hl.Literal]; ok {
				hl.CardStatus = string(cs.State)
				hl.CardID = cs.CardID
				hl.Reps = cs.Reps
				hl.Lapses = cs.Lapses
				hl.Stability = cs.Stability
			} else if cs, ok := known.Hanzi[lit]; ok {
				hl.CardStatus = string(cs.State)
				hl.CardID = cs.CardID
				hl.Reps = cs.Reps
				hl.Lapses = cs.Lapses
				hl.Stability = cs.Stability
			}
		}
		hanziLayers = append(hanziLayers, hl)
	}

	if word != nil {
		regs, notePT, refStd, extraPT, meta := e.surfaceRegistersAndNotesLocked(word.Simplified, cedicts)
		if len(regs) > 0 {
			word.Registers = regs
			word.RegisterLabels = DescribeRegisters(regs)
		}
		if meta != nil {
			word.LexMeta = meta
		}
		badge, badgeCls := FormatPrimaryBadge(regs, meta)
		word.PrimaryBadge = badge
		word.PrimaryBadgeClass = badgeCls
		if notePT != "" {
			word.NotePT = notePT
		}
		if refStd != "" {
			word.RefStandard = refStd
		}
		if len(extraPT) > 0 {
			word.MeaningsPT = appendUniqueStrings(word.MeaningsPT, extraPT...)
		}

		if known != nil {
			if word.VocabID != "" {
				if cs, ok := known.VocabByID[word.VocabID]; ok {
					word.CardStatus = string(cs.State)
					word.CardID = cs.CardID
					word.Lapses = cs.Lapses
				}
			}
			if word.CardStatus == "none" {
				if cs, ok := known.VocabBySimplified[word.Simplified]; ok {
					word.CardStatus = string(cs.State)
					word.CardID = cs.CardID
					word.Lapses = cs.Lapses
				}
			}
		}

		// Compute Hanzi-First gate readiness
		minStab := 1.0
		if known != nil && known.HanziUnlockMinStab > 0 {
			minStab = known.HanziUnlockMinStab
		}
		seenMissing := make(map[string]struct{}, len(hanziLayers))
		var missing []string
		for _, hl := range hanziLayers {
			if _, seen := seenMissing[hl.Literal]; seen {
				continue
			}
			seenMissing[hl.Literal] = struct{}{}
			ready := known != nil && hl.Reps > 0 && hl.Stability >= minStab
			if !ready {
				missing = append(missing, hl.Literal)
			}
		}
		word.MissingHanzi = missing
		word.HanziGateReady = len(missing) == 0
	}

	if posTags == nil {
		posTags = []PoSTag{}
	}

	return word, hanziLayers, posTags, found
}

func (e *Engine) lookupHanziLocked(lit string) (domain.Hanzi, bool) {
	if h, ok := e.hanziByLit[lit]; ok {
		return h, true
	}
	if h, ok := e.hanziByTrad[lit]; ok {
		return h, true
	}
	rs := []rune(lit)
	if len(rs) == 1 {
		if jp, ok := jpShinjitaiMap[rs[0]]; ok {
			if h, ok := e.hanziByLit[string(jp.Simp)]; ok {
				return h, true
			}
		}
	}
	return domain.Hanzi{}, false
}

// AudioURLFromKey converts a portable storage key (e.g. "cmn/cmn-发展.mp3") into a local HTTP media URL.
func AudioURLFromKey(storageKey string) string {
	k := strings.TrimSpace(storageKey)
	if k == "" {
		return ""
	}
	return "/media/" + strings.TrimPrefix(k, "/")
}
