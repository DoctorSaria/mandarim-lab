package main

import (
	"sort"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/anki"
	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

type vocabGroupKey struct {
	simplified  string
	traditional string
	pinyin      string
}

// CatalogBundle holds the merged Hanzi-First catalog ready for PostgreSQL bulk upsert.
type CatalogBundle struct {
	Hanzi    []domain.Hanzi
	Vocab    []domain.VocabItem
	Syllabus []domain.HSKSyllabusEntry
}

// BuildCatalog merges Make Me a Hanzi, Anki HSK notes, and CC-CEDICT single-character entries
// following the Hanzi-First architecture.
func BuildCatalog(mmah map[string]*domain.Hanzi, notes []anki.RawNote, cedict []domain.CedictEntry) CatalogBundle {
	hanziMap := make(map[string]*domain.Hanzi, len(mmah)+500)
	for k, v := range mmah {
		copyH := *v
		hanziMap[k] = &copyH
	}

	vocabOrder := make([]vocabGroupKey, 0, len(notes))
	vocabByKey := make(map[vocabGroupKey]*domain.VocabItem, len(notes))
	syllabus := make([]domain.HSKSyllabusEntry, 0, len(notes))

	for _, n := range notes {
		key := vocabGroupKey{
			simplified:  n.Simplified,
			traditional: n.Traditional,
			pinyin:      n.Pinyin,
		}

		if existing, exists := vocabByKey[key]; exists {
			if n.HSKLevel > 0 && (existing.HSKLevelMin == 0 || n.HSKLevel < existing.HSKLevelMin) {
				existing.HSKLevelMin = n.HSKLevel
			}
			existing.HSKLevels = appendUniqueInt16(existing.HSKLevels, n.HSKLevel)
			existing.PoSTags = appendUniqueStr(existing.PoSTags, n.PoSTags...)
			existing.MeaningsEN = appendUniqueStr(existing.MeaningsEN, n.MeaningsEN...)
			if existing.AudioStorageKey == "" && n.AudioStorageKey != "" {
				existing.AudioStorageKey = n.AudioStorageKey
				existing.AudioOriginalName = n.AudioFilename
			}
			if existing.Zhuyin == "" && n.Zhuyin != "" {
				existing.Zhuyin = n.Zhuyin
			}
		} else {
			var hskLevels []int16
			if n.HSKLevel > 0 {
				hskLevels = []int16{n.HSKLevel}
			}
			item := &domain.VocabItem{
				Simplified:        n.Simplified,
				Traditional:       n.Traditional,
				Pinyin:            n.Pinyin,
				PinyinNumbered:    dictionary.MarksToNumbered(n.Pinyin),
				Zhuyin:            n.Zhuyin,
				PoSTags:           appendUniqueStr(nil, n.PoSTags...),
				MeaningsEN:        appendUniqueStr(nil, n.MeaningsEN...),
				MeaningsPT:        []string{},
				MeaningRawHTML:    n.MeaningRawHTML,
				HSKLevelMin:       n.HSKLevel,
				HSKLevels:         hskLevels,
				AudioStorageKey:   n.AudioStorageKey,
				AudioOriginalName: n.AudioFilename,
				AnkiGUID:          n.GUID,
			}
			vocabByKey[key] = item
			vocabOrder = append(vocabOrder, key)
		}

		syllabus = append(syllabus, domain.HSKSyllabusEntry{
			Simplified:  n.Simplified,
			Traditional: n.Traditional,
			Pinyin:      n.Pinyin,
			HSKLevel:    n.HSKLevel,
			HSKLabel:    n.HSKLabel,
			PoSRaw:      n.PoSRaw,
			DeckOrder:   n.DeckOrder,
			AnkiNoteID:  n.NoteID,
		})

		// Ensure every constituent Hanzi exists and track minimum HSK level.
		for _, r := range domain.ExtractHanziRunes(n.Simplified) {
			lit := string(r)
			h, ok := hanziMap[lit]
			if !ok {
				h = &domain.Hanzi{
					Literal:        lit,
					PinyinReadings: []string{},
					ZhuyinReadings: []string{},
					MeaningsEN:     []string{},
					MeaningsPT:     []string{},
					PoSTags:        []string{},
				}
				hanziMap[lit] = h
			}
			if n.HSKLevel > 0 && (h.HSKLevelMin == 0 || n.HSKLevel < h.HSKLevelMin) {
				h.HSKLevelMin = n.HSKLevel
			}
		}

		// Enrich standalone 1-char Hanzi entries with readings, PoS, meanings, and audio.
		if utf8.RuneCountInString(n.Simplified) == 1 {
			h := hanziMap[n.Simplified]
			if h != nil {
				h.IsStandaloneWord = true
				if h.Traditional == "" && n.Traditional != "" {
					h.Traditional = n.Traditional
				}
				h.PinyinReadings = appendUniqueStr(h.PinyinReadings, n.Pinyin)
				h.ZhuyinReadings = appendUniqueStr(h.ZhuyinReadings, n.Zhuyin)
				h.PoSTags = appendUniqueStr(h.PoSTags, n.PoSTags...)
				h.MeaningsEN = appendUniqueStr(h.MeaningsEN, n.MeaningsEN...)
				if h.AudioStorageKey == "" && n.AudioStorageKey != "" {
					h.AudioStorageKey = n.AudioStorageKey
				}
			}
		}
	}

	// Complement single-char Hanzi with CC-CEDICT if Make Me a Hanzi or .apkg lacked details.
	for _, e := range cedict {
		if utf8.RuneCountInString(e.Simplified) != 1 {
			continue
		}
		h, ok := hanziMap[e.Simplified]
		if !ok {
			continue
		}
		if h.Traditional == "" && e.Traditional != "" {
			h.Traditional = e.Traditional
		}
		if len(h.PinyinReadings) == 0 && e.PinyinMarks != "" {
			h.PinyinReadings = appendUniqueStr(h.PinyinReadings, e.PinyinMarks)
		}
		if len(h.MeaningsEN) == 0 && len(e.Definitions) > 0 {
			h.MeaningsEN = appendUniqueStr(h.MeaningsEN, e.Definitions...)
		}
		if len(h.PoSTags) == 0 && len(e.PoSTags) > 0 {
			h.PoSTags = appendUniqueStr(h.PoSTags, e.PoSTags...)
		}
	}

	vocabs := make([]domain.VocabItem, 0, len(vocabOrder))
	for _, k := range vocabOrder {
		v := vocabByKey[k]
		sort.Slice(v.HSKLevels, func(i, j int) bool { return v.HSKLevels[i] < v.HSKLevels[j] })
		vocabs = append(vocabs, *v)
	}

	hanziList := make([]domain.Hanzi, 0, len(hanziMap))
	for _, h := range hanziMap {
		hanziList = append(hanziList, *h)
	}
	sort.Slice(hanziList, func(i, j int) bool { return hanziList[i].Literal < hanziList[j].Literal })

	return CatalogBundle{
		Hanzi:    hanziList,
		Vocab:    vocabs,
		Syllabus: syllabus,
	}
}

func appendUniqueStr(dst []string, items ...string) []string {
	if dst == nil {
		dst = []string{}
	}
	for _, item := range items {
		if item == "" {
			continue
		}
		found := false
		for _, ex := range dst {
			if ex == item {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, item)
		}
	}
	return dst
}

func appendUniqueInt16(dst []int16, v int16) []int16 {
	if v == 0 {
		return dst
	}
	for _, ex := range dst {
		if ex == v {
			return dst
		}
	}
	return append(dst, v)
}
