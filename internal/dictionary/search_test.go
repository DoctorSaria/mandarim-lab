package dictionary

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func newSearchTestEngine() *Engine {
	hanzi := []domain.Hanzi{
		{Literal: "学", Traditional: "學", PinyinReadings: []string{"xué"}, MeaningsEN: []string{"to study", "learn"}, Radical: "子", StrokeCount: 8, HSKLevelMin: 1, IsStandaloneWord: true},
		{Literal: "雪", Traditional: "雪", PinyinReadings: []string{"xuě"}, MeaningsEN: []string{"snow"}, Radical: "雨", StrokeCount: 11, HSKLevelMin: 2, IsStandaloneWord: true},
		{Literal: "血", Traditional: "血", PinyinReadings: []string{"xuè"}, MeaningsEN: []string{"blood"}, Radical: "血", StrokeCount: 6, HSKLevelMin: 4, IsStandaloneWord: true},
		{Literal: "好", Traditional: "好", PinyinReadings: []string{"hǎo"}, MeaningsEN: []string{"good"}, MeaningsPT: []string{"bom"}, Radical: "女", StrokeCount: 6, HSKLevelMin: 1, IsStandaloneWord: true},
	}
	vocabs := []domain.VocabItem{
		{ID: "v-xs", Simplified: "学生", Traditional: "學生", Pinyin: "xuéshēng", PinyinNumbered: "xue2 sheng1", PoSTags: []string{"名"}, MeaningsEN: []string{"student"}, MeaningsPT: []string{"estudante"}, HSKLevelMin: 1},
		{ID: "v-xx", Simplified: "学习", Traditional: "學習", Pinyin: "xuéxí", PinyinNumbered: "xue2 xi2", PoSTags: []string{"动"}, MeaningsEN: []string{"to study", "to learn"}, HSKLevelMin: 1},
	}
	cedict := []domain.CedictEntry{
		{Simplified: "学院", Traditional: "學院", PinyinNumbered: "xue2 yuan4", PinyinMarks: "xuéyuàn", Definitions: []string{"college", "academy"}, PoSTags: []string{"名"}},
	}
	return NewEngine(hanzi, vocabs, cedict)
}

func TestEngineSearchMultiKey(t *testing.T) {
	t.Parallel()
	eng := newSearchTestEngine()
	known := &UserKnownSnapshot{
		Hanzi:             map[string]CardSummary{"学": {CardID: "c1", State: domain.FSRSStateReview}},
		VocabBySimplified: map[string]CardSummary{"学生": {CardID: "c2", State: domain.FSRSStateNew}},
	}

	cases := []struct {
		name      string
		query     SearchQuery
		wantFirst string
		wantKind  string
	}{
		{name: "exact hanzi", query: SearchQuery{Text: "学"}, wantFirst: "学", wantKind: "hanzi"},
		{name: "pinyin toneless", query: SearchQuery{Text: "xuesheng"}, wantFirst: "学生", wantKind: "vocab"},
		{name: "pinyin numbered", query: SearchQuery{Text: "xue2 xi2"}, wantFirst: "学习", wantKind: "vocab"},
		{name: "english meaning cedict", query: SearchQuery{Text: "academy"}, wantFirst: "学院", wantKind: "cedict"},
		{name: "portuguese meaning hanzi", query: SearchQuery{Text: "bom"}, wantFirst: "好", wantKind: "hanzi"},
		{name: "radical and strokes", query: SearchQuery{Radical: "子", Strokes: 8}, wantFirst: "学", wantKind: "hanzi"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := eng.Search(tc.query, known)
			if len(hits) == 0 {
				t.Fatalf("expected hits for %+v, got 0", tc.query)
			}
			if hits[0].Simplified != tc.wantFirst || hits[0].Kind != tc.wantKind {
				t.Fatalf("got first=(%s,%s), want (%s,%s)", hits[0].Simplified, hits[0].Kind, tc.wantFirst, tc.wantKind)
			}
		})
	}

	words := eng.FindWordsContainingHanzi("学", known, 10)
	if len(words) < 3 {
		t.Fatalf("expected >= 3 words containing 学, got %d", len(words))
	}

	confs := eng.SampleToneConfusables("学", 4)
	if len(confs) != 2 {
		t.Fatalf("expected 2 tone confusables for 学 (雪, 血), got %d", len(confs))
	}
}
