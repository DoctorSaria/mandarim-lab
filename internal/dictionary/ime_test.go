package dictionary

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestIMECandidatesLookupPrefixComposeAndKnownBoost(t *testing.T) {
	eng := NewEngine(
		[]domain.Hanzi{
			{Literal: "我", PinyinReadings: []string{"wǒ"}, MeaningsEN: []string{"I; me"}, HSKLevelMin: 1},
			{Literal: "握", PinyinReadings: []string{"wò"}, MeaningsEN: []string{"to hold"}, HSKLevelMin: 4},
			{Literal: "女", PinyinReadings: []string{"nǚ"}, MeaningsEN: []string{"female; woman"}, HSKLevelMin: 1},
			{Literal: "妈", PinyinReadings: []string{"mā"}, MeaningsEN: []string{"mom"}, HSKLevelMin: 1},
			{Literal: "马", PinyinReadings: []string{"mǎ"}, MeaningsEN: []string{"horse"}, HSKLevelMin: 2},
			{Literal: "吗", PinyinReadings: []string{"ma"}, MeaningsEN: []string{"question particle"}, HSKLevelMin: 1},
		},
		[]domain.VocabItem{
			{ID: "v-zhongguo", Simplified: "中国", Traditional: "中國", Pinyin: "zhōng guó", PinyinNumbered: "zhong1 guo2", MeaningsEN: []string{"China"}, HSKLevelMin: 1},
			{ID: "v-xihuan", Simplified: "喜欢", Traditional: "喜歡", Pinyin: "xǐ huan", PinyinNumbered: "xi3 huan5", MeaningsEN: []string{"to like"}, HSKLevelMin: 1},
			{ID: "v-xuexi", Simplified: "学习", Traditional: "學習", Pinyin: "xué xí", PinyinNumbered: "xue2 xi2", MeaningsEN: []string{"to study"}, HSKLevelMin: 1},
		},
		[]domain.CedictEntry{
			{Simplified: "中共", Traditional: "中共", PinyinMarks: "Zhōng gòng", PinyinNumbered: "zhong1 gong4", Definitions: []string{"CCP"}},
			{Simplified: "学习机", Traditional: "學習機", PinyinMarks: "xué xí jī", PinyinNumbered: "xue2 xi2 ji1", Definitions: []string{"learning machine"}},
		},
	)

	t.Run("single syllable common hanzi ranks first", func(t *testing.T) {
		cands := eng.IMECandidates("wo", nil, 5)
		if len(cands) == 0 || cands[0].Text != "我" {
			t.Fatalf("expected 我 first for 'wo', got %+v", cands)
		}
	})

	t.Run("v maps to umlaut u", func(t *testing.T) {
		cands := eng.IMECandidates("nv", nil, 5)
		if len(cands) == 0 || cands[0].Text != "女" {
			t.Fatalf("expected 女 first for 'nv', got %+v", cands)
		}
	})

	t.Run("tone digit filters homophones", func(t *testing.T) {
		c1 := eng.IMECandidates("ma1", nil, 5)
		if len(c1) == 0 || c1[0].Text != "妈" {
			t.Fatalf("expected 妈 first for 'ma1', got %+v", c1)
		}
		c3 := eng.IMECandidates("ma3", nil, 5)
		if len(c3) == 0 || c3[0].Text != "马" {
			t.Fatalf("expected 马 first for 'ma3', got %+v", c3)
		}
	})

	t.Run("exact multi-syllable and prefix completion", func(t *testing.T) {
		exact := eng.IMECandidates("zhongguo", nil, 5)
		if len(exact) == 0 || exact[0].Text != "中国" {
			t.Fatalf("expected 中国 for 'zhongguo', got %+v", exact)
		}
		pref := eng.IMECandidates("zhongg", nil, 5)
		found := false
		for _, c := range pref {
			if c.Text == "中国" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected prefix match 中国 for 'zhongg', got %+v", pref)
		}
	})

	t.Run("greedy composition builds multi-word phrase plus partial chunk", func(t *testing.T) {
		cands := eng.IMECandidates("woxihuan", nil, 9)
		if len(cands) < 2 || cands[0].Text != "我喜欢" || cands[0].Consumed != 8 {
			t.Fatalf("expected composed 我喜欢 (consumed=8) first, got %+v", cands)
		}
		hasPartial := false
		for _, c := range cands[1:] {
			if c.Text == "我" && c.Consumed == 2 {
				hasPartial = true
				break
			}
		}
		if !hasPartial {
			t.Fatalf("expected partial candidate 我 (consumed=2) in %+v", cands)
		}
	})

	t.Run("user known vocab receives priority boost", func(t *testing.T) {
		known := &UserKnownSnapshot{
			Hanzi: map[string]CardSummary{
				"握": {CardID: "c1", State: domain.FSRSStateReview, Reps: 4},
			},
		}
		cands := eng.IMECandidates("wo", known, 5)
		if len(cands) == 0 || cands[0].Text != "握" {
			t.Fatalf("expected known Hanzi 握 boosted first, got %+v", cands)
		}
	})
}
