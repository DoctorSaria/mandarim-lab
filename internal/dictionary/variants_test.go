package dictionary

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestJPShinjitaiTableIntegrity(t *testing.T) {
	for orig, entry := range jpShinjitaiMap {
		if orig == entry.Simp {
			t.Fatalf("jpShinjitaiMap[%q] equals Simp %q", orig, entry.Simp)
		}
		if entry.Trad != 0 && orig == entry.Trad {
			t.Fatalf("jpShinjitaiMap[%q] equals Trad %q", orig, entry.Trad)
		}
	}
	for _, excluded := range []rune{'国', '学', '体', '来', '恋', '漢', '館', '顔', '並', '偽', '芸', '弁', '浜'} {
		if _, ok := jpShinjitaiMap[excluded]; ok {
			t.Fatalf("rune %q should not be in jpShinjitaiMap", excluded)
		}
	}
}

func newVariantTestEngine() *Engine {
	return NewEngine(
		[]domain.Hanzi{
			{Literal: "晓", Traditional: "曉", PinyinReadings: []string{"xiǎo"}, MeaningsEN: []string{"dawn"}, PoSTags: []string{"名"}},
			{Literal: "气", Traditional: "氣", PinyinReadings: []string{"qì"}, MeaningsEN: []string{"air", "gas"}, PoSTags: []string{"名"}},
			{Literal: "雨", Traditional: "雨", PinyinReadings: []string{"yǔ"}, MeaningsEN: []string{"rain"}, PoSTags: []string{"名"}},
			{Literal: "凌", Traditional: "凌", PinyinReadings: []string{"líng"}, MeaningsEN: []string{"approach"}},
			{Literal: "学", Traditional: "學", PinyinReadings: []string{"xué"}, MeaningsEN: []string{"study"}, PoSTags: []string{"动"}},
			{Literal: "习", Traditional: "習", PinyinReadings: []string{"xí"}, MeaningsEN: []string{"practice"}, PoSTags: []string{"动"}},
		},
		[]domain.VocabItem{
			{ID: "v-xuexi", Simplified: "学习", Traditional: "學習", Pinyin: "xué xí", PoSTags: []string{"动"}, MeaningsEN: []string{"to study"}, HSKLevelMin: 1},
		},
		nil,
	)
}

func TestAnalyzeScriptVariant(t *testing.T) {
	eng := newVariantTestEngine()
	cases := []struct {
		in       string
		wantSimp string
		wantKind ScriptVariantKind
	}{
		{"暁", "晓", VariantJapanese},
		{"気", "气", VariantJapanese},
		{"凌 暁雨", "凌 晓雨", VariantJapanese},
		{"氣", "气", VariantTraditional},
		{"曉", "晓", VariantTraditional},
		{"學習", "学习", VariantTraditional},
		{"气", "气", VariantNone},
		{"学习", "学习", VariantNone},
		{"学習", "学习", VariantTraditional}, // 学 is SC, 習 is TC
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got := eng.AnalyzeScriptVariant(tc.in)
			if got.Simplified != tc.wantSimp || got.Kind != tc.wantKind {
				t.Fatalf("AnalyzeScriptVariant(%q) = {Simp:%q Kind:%q}, want {Simp:%q Kind:%q}", tc.in, got.Simplified, got.Kind, tc.wantSimp, tc.wantKind)
			}
		})
	}
}

func TestSearchAndLookupVariants(t *testing.T) {
	eng := newVariantTestEngine()

	cases := []struct {
		query    string
		wantSimp string
	}{
		{"暁", "晓"},
		{"気", "气"},
		{"氣", "气"},
		{"學習", "学习"},
	}

	for _, tc := range cases {
		t.Run("search/"+tc.query, func(t *testing.T) {
			hits := eng.Search(SearchQuery{Text: tc.query, Limit: 5}, nil)
			if len(hits) == 0 || hits[0].Simplified != tc.wantSimp {
				t.Fatalf("Search(%q) = %+v, want top Simplified=%q", tc.query, hits, tc.wantSimp)
			}
		})
		t.Run("lookup/"+tc.query, func(t *testing.T) {
			w, hl, _, ok := eng.LookupWord(tc.query, nil)
			if !ok || w == nil || w.Simplified != tc.wantSimp {
				t.Fatalf("LookupWord(%q) = (word:%+v ok:%v), want Simplified=%q", tc.query, w, ok, tc.wantSimp)
			}
			if len(hl) == 0 {
				t.Fatalf("LookupWord(%q) returned empty Hanzi layers", tc.query)
			}
		})
	}
}
