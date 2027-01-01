package dictionary

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestClassifyCedictRegisters(t *testing.T) {
	tests := []struct {
		name  string
		entry domain.CedictEntry
		want  []string
	}{
		{
			name: "internet acg femboy",
			entry: domain.CedictEntry{
				Simplified:     "伪娘",
				Traditional:    "偽娘",
				PinyinNumbered: "wei3 niang2",
				Definitions:    []string{"(ACG) femboy"},
			},
			want: []string{RegInternet},
		},
		{
			name: "vulgar and slang",
			entry: domain.CedictEntry{
				Simplified:     "娘炮",
				Traditional:    "娘炮",
				PinyinNumbered: "niang2 pao4",
				Definitions:    []string{"(slang) effeminate man/sissy", "(derog.)"},
			},
			want: []string{RegSlang, RegVulgar},
		},
		{
			name: "archaic literary",
			entry: domain.CedictEntry{
				Simplified:     "令牌",
				Traditional:    "令牌",
				PinyinNumbered: "ling4 pai2",
				Definitions:    []string{"(archaic) wooden or metal token of authority"},
			},
			want: []string{RegArchaic},
		},
		{
			name: "proper noun place",
			entry: domain.CedictEntry{
				Simplified:     "北京",
				Traditional:    "北京",
				PinyinNumbered: "Bei3 jing1",
				Definitions:    []string{"Beijing, capital of China"},
			},
			want: []string{RegProperNoun},
		},
		{
			name: "variant entry",
			entry: domain.CedictEntry{
				Simplified:     "麽",
				Traditional:    "麼",
				PinyinNumbered: "me5",
				Definitions:    []string{"variant of 么[me5]"},
				VariantOf:      "么[me5]",
			},
			want: []string{RegTypoVariant},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyCedictRegisters(tc.entry)
			for _, w := range tc.want {
				if !hasRegister(got, w) {
					t.Errorf("expected register %q in %v", w, got)
				}
			}
		})
	}
}

func TestExtraLexiconMergesWithoutDuplicatingHSK(t *testing.T) {
	vocabs := []domain.VocabItem{
		{
			ID:          "v-kaiche",
			Simplified:  "开车",
			Traditional: "開車",
			Pinyin:      "kāi chē",
			MeaningsEN:  []string{"to drive a car"},
			HSKLevelMin: 2,
		},
	}
	cedict := []domain.CedictEntry{
		{
			Simplified:     "伪娘",
			Traditional:    "偽娘",
			PinyinNumbered: "wei3 niang2",
			PinyinMarks:    "wěi niáng",
			Definitions:    []string{"(ACG) femboy"},
		},
		{
			Simplified:     "开车",
			Traditional:    "開車",
			PinyinNumbered: "kai1 che1",
			PinyinMarks:    "kāi chē",
			Definitions:    []string{"to drive a car"},
		},
	}

	eng := NewEngine(nil, vocabs, cedict)

	// HSK entry stays in HSK and receives complementary register/note without duplication.
	hskHits := eng.Search(SearchQuery{Text: "开车", Limit: 10}, nil)
	countKaiche := 0
	for _, h := range hskHits {
		if h.Simplified == "开车" {
			countKaiche++
			if h.HSKLevelMin != 2 {
				t.Errorf("expected 开车 to stay HSK 2, got %d", h.HSKLevelMin)
			}
			if !hasRegister(h.Registers, RegVulgar) || !hasRegister(h.Registers, RegInternet) {
				t.Errorf("expected complementary registers on HSK 开车, got %v", h.Registers)
			}
		}
	}
	if countKaiche != 1 {
		t.Errorf("expected exactly 1 hit for 开车, got %d", countKaiche)
	}

	// Non-HSK filter must exclude 开车 and include curated extra entries like 非凡者 and 酱紫.
	nonHSKHits := eng.Search(SearchQuery{HSKLevel: -1, Register: RegArchaic, Limit: 100}, nil)
	foundBeyonder := false
	for _, h := range nonHSKHits {
		if h.Simplified == "开车" {
			t.Errorf("HSK word 开车 should not appear under non-HSK filter")
		}
		if h.Simplified == "非凡者" {
			foundBeyonder = true
		}
	}
	if !foundBeyonder {
		t.Errorf("expected 非凡者 in non-HSK archaic filter")
	}

	// Ensure 伪娘 merges with CC-CEDICT instead of duplicating.
	femHits := eng.Search(SearchQuery{Text: "伪娘", Limit: 10}, nil)
	countFem := 0
	for _, h := range femHits {
		if h.Simplified == "伪娘" {
			countFem++
		}
	}
	if countFem != 1 {
		t.Errorf("expected exactly 1 merged hit for 伪娘, got %d", countFem)
	}

	// Ensure typo_variant browse returns 酱紫 with RefStandard=这样子,
	// while dated memes like 蓝瘦香菇 stay hidden from default browse until "dated" or direct query!
	typoHits := eng.Search(SearchQuery{HSKLevel: -1, Register: RegTypoVariant, Limit: 100}, nil)
	foundJiangzi := false
	for _, h := range typoHits {
		if h.Simplified == "蓝瘦香菇" {
			t.Errorf("dated archive meme 蓝瘦香菇 should not appear in default typo_variant browse")
		}
		if h.Simplified == "酱紫" {
			foundJiangzi = true
			if h.RefStandard != "这样子" {
				t.Errorf("expected 酱紫 ref_standard=这样子, got %q", h.RefStandard)
			}
		}
	}
	if !foundJiangzi {
		t.Errorf("expected 酱紫 in typo_variant browse results")
	}

	// Explicit dated browse returns 蓝瘦香菇 with archive badge.
	datedHits := eng.Search(SearchQuery{HSKLevel: -1, Register: RegDated, Limit: 50}, nil)
	foundMeme := false
	for _, h := range datedHits {
		if h.Simplified == "蓝瘦香菇" {
			foundMeme = true
			if h.PrimaryBadge == "" || h.PrimaryBadgeClass != "reg-dated" {
				t.Errorf("expected dated primary badge for 蓝瘦香菇, got %q / %q", h.PrimaryBadge, h.PrimaryBadgeClass)
			}
		}
	}
	if !foundMeme {
		t.Errorf("expected 蓝瘦香菇 in dated archive browse")
	}

	// Direct search still finds Layer 2 archive memes!
	directHits := eng.Search(SearchQuery{Text: "蓝瘦香菇", Limit: 5}, nil)
	if len(directHits) == 0 || directHits[0].Simplified != "蓝瘦香菇" {
		t.Errorf("expected direct search to find 蓝瘦香菇, got %v", directHits)
	}

	// HSK word 开车 keeps its main meaning clean and exposes AltSensePT separately.
	kcHits := eng.Search(SearchQuery{Text: "开车", Limit: 5}, nil)
	for _, h := range kcHits {
		if h.Simplified == "开车" {
			if len(h.MeaningsPT) != 0 {
				t.Errorf("expected HSK 开车 main MeaningsPT to stay clean, got %v", h.MeaningsPT)
			}
			if h.LexMeta == nil || len(h.LexMeta.AltSensePT) == 0 || h.LexMeta.AltSenseLabel == "" {
				t.Errorf("expected AltSense metadata on 开车, got %+v", h.LexMeta)
			}
		}
	}
}
