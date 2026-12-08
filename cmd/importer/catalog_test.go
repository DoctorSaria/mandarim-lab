package main

import (
	"reflect"
	"testing"

	"github.com/rubuska/mandarim-lab/internal/anki"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestBuildCatalogHanziFirst(t *testing.T) {
	mmah := map[string]*domain.Hanzi{
		"发": {
			Literal:        "发",
			PinyinReadings: []string{"fā"},
			MeaningsEN:     []string{"send out"},
			Radical:        "又",
			StrokeCount:    5,
		},
		"展": {
			Literal:        "展",
			PinyinReadings: []string{"zhǎn"},
			MeaningsEN:     []string{"open; expand"},
			Radical:        "尸",
			StrokeCount:    10,
		},
		"和": {
			Literal:        "和",
			PinyinReadings: []string{"hé"},
			MeaningsEN:     []string{"harmony"},
			Radical:        "口",
		},
	}

	notes := []anki.RawNote{
		{
			NoteID:          1,
			GUID:            "g1",
			HSKLevel:        3,
			HSKLabel:        "HSK 3",
			DeckOrder:       1,
			Simplified:      "发展",
			Traditional:     "發展",
			Pinyin:          "fāzhǎn",
			Zhuyin:          "ㄈㄚ ㄓㄢˇ",
			PoSRaw:          "动",
			PoSTags:         []string{"动"},
			MeaningsEN:      []string{"development", "to develop"},
			AudioFilename:   "cmn-发展.mp3",
			AudioStorageKey: "cmn/cmn-发展.mp3",
		},
		{
			NoteID:          2,
			GUID:            "g2",
			HSKLevel:        1,
			HSKLabel:        "HSK 1",
			DeckOrder:       1,
			Simplified:      "和",
			Traditional:     "和",
			Pinyin:          "hé",
			Zhuyin:          "ㄏㄜˊ",
			PoSRaw:          "连",
			PoSTags:         []string{"连"},
			MeaningsEN:      []string{"and"},
			AudioFilename:   "cmn-和.mp3",
			AudioStorageKey: "cmn/cmn-和.mp3",
		},
		{
			NoteID:          3,
			GUID:            "g3",
			HSKLevel:        7,
			HSKLabel:        "HSK 7-9",
			DeckOrder:       1,
			Simplified:      "和",
			Traditional:     "和",
			Pinyin:          "hé",
			Zhuyin:          "ㄏㄜˊ",
			PoSRaw:          "形",
			PoSTags:         []string{"形"},
			MeaningsEN:      []string{"harmonious"},
			AudioFilename:   "cmn-和.mp3",
			AudioStorageKey: "cmn/cmn-和.mp3",
		},
	}

	cedict := []domain.CedictEntry{
		{
			Simplified:  "新",
			Traditional: "新",
			PinyinMarks: "xīn",
			Definitions: []string{"new"},
			PoSTags:     []string{"形"},
		},
	}

	bundle := BuildCatalog(mmah, notes, cedict)

	// Vocab deduplicated: 发展 + 和 => 2 items, while Syllabus preserves all 3 entries.
	if len(bundle.Vocab) != 2 {
		t.Fatalf("got %d vocab items, want 2", len(bundle.Vocab))
	}
	if len(bundle.Syllabus) != 3 {
		t.Fatalf("got %d syllabus entries, want 3", len(bundle.Syllabus))
	}

	// Check merged 和 vocab item
	var heVocab domain.VocabItem
	for _, v := range bundle.Vocab {
		if v.Simplified == "和" {
			heVocab = v
		}
	}
	if heVocab.HSKLevelMin != 1 || !reflect.DeepEqual(heVocab.HSKLevels, []int16{1, 7}) {
		t.Fatalf("和 HSK merge mismatch: min=%d levels=%v", heVocab.HSKLevelMin, heVocab.HSKLevels)
	}
	if !reflect.DeepEqual(heVocab.PoSTags, []string{"连", "形"}) {
		t.Fatalf("和 PoSTags = %v, want [连 形]", heVocab.PoSTags)
	}

	// Check Hanzi-First enrichment
	byLit := make(map[string]domain.Hanzi)
	for _, h := range bundle.Hanzi {
		byLit[h.Literal] = h
	}
	if byLit["发"].HSKLevelMin != 3 || byLit["发"].IsStandaloneWord {
		t.Fatalf("unexpected 发 hanzi: %+v", byLit["发"])
	}
	if byLit["和"].HSKLevelMin != 1 || !byLit["和"].IsStandaloneWord || byLit["和"].AudioStorageKey != "cmn/cmn-和.mp3" {
		t.Fatalf("unexpected standalone 和 hanzi: %+v", byLit["和"])
	}
	if byLit["和"].MeaningsEN[0] != "harmony" {
		t.Fatalf("Make Me a Hanzi meaning should remain first: %v", byLit["和"].MeaningsEN)
	}
}
