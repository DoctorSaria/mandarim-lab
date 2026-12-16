package games

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

func newPhonologyTestEngine() *dictionary.Engine {
	return dictionary.NewEngine(
		[]domain.Hanzi{
			{Literal: "我", PinyinReadings: []string{"wǒ"}},
			{Literal: "想", PinyinReadings: []string{"xiǎng"}},
			{Literal: "去", PinyinReadings: []string{"qù"}},
			{Literal: "听", PinyinReadings: []string{"tīng"}},
			{Literal: "音", PinyinReadings: []string{"yīn"}},
			{Literal: "乐", PinyinReadings: []string{"lè", "yuè"}},
			{Literal: "你", PinyinReadings: []string{"nǐ"}},
			{Literal: "好", PinyinReadings: []string{"hǎo"}},
			{Literal: "一", PinyinReadings: []string{"yī"}},
			{Literal: "个", PinyinReadings: []string{"gè"}},
			{Literal: "天", PinyinReadings: []string{"tiān"}},
			{Literal: "不", PinyinReadings: []string{"bù"}},
			{Literal: "是", PinyinReadings: []string{"shì"}},
			{Literal: "哪", PinyinReadings: []string{"nǎ"}},
			{Literal: "儿", PinyinReadings: []string{"ér"}},
			{Literal: "点", PinyinReadings: []string{"diǎn"}},
			{Literal: "垃", PinyinReadings: []string{"lā"}},
			{Literal: "圾", PinyinReadings: []string{"jī"}},
		},
		[]domain.VocabItem{
			{ID: "v-music", Simplified: "音乐", Pinyin: "yīnyuè", PinyinNumbered: "yin1 yue4", MeaningsEN: []string{"music"}},
			{ID: "v-hello", Simplified: "你好", Pinyin: "nǐhǎo", PinyinNumbered: "ni3 hao3", MeaningsEN: []string{"hello"}},
			{ID: "v-one", Simplified: "一个", Pinyin: "yī gè", PinyinNumbered: "yi1 ge4", MeaningsEN: []string{"one"}},
			{ID: "v-day", Simplified: "一天", Pinyin: "yī tiān", PinyinNumbered: "yi1 tian1", MeaningsEN: []string{"one day"}},
			{ID: "v-not", Simplified: "不是", Pinyin: "bù shì", PinyinNumbered: "bu4 shi4", MeaningsEN: []string{"is not"}},
			{ID: "v-where", Simplified: "哪儿", Pinyin: "nǎr", PinyinNumbered: "na3 r5", MeaningsEN: []string{"where"}},
			{ID: "v-little", Simplified: "一点儿", Pinyin: "yìdiǎnr", PinyinNumbered: "yi4 dian3 r5", MeaningsEN: []string{"a little"}},
			{ID: "v-trash", Simplified: "垃圾", Pinyin: "lè sè", PinyinNumbered: "le4 se4", MeaningsEN: []string{"trash"}},
		},
		nil,
	)
}

func TestMainlandPhonologyAndTypingChecker(t *testing.T) {
	t.Parallel()
	eng := newPhonologyTestEngine()

	cases := []struct {
		name         string
		sentence     string
		answer       string
		wantOK       bool
		wantMode     string
		wantStatus0  string
		wantContains string
	}{
		{
			name:     "contextual word reading music yue4",
			sentence: "我听音乐",
			answer:   "wo3 ting1 yin1 yue4",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:     "mainland override la1 ji1 over taiwan le4 se4",
			sentence: "垃圾",
			answer:   "la1 ji1",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:        "reject Taiwan reading le4 se4 when Mainland override is active",
			sentence:    "垃圾",
			answer:      "le4 se4",
			wantOK:      false,
			wantMode:    "pinyin",
			wantStatus0: "wrong",
		},
		{
			name:     "tone sandhi yi2 before 4th tone",
			sentence: "一个",
			answer:   "yi2 ge4",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:     "tone sandhi yi4 before 1st tone",
			sentence: "一天",
			answer:   "yi4 tian1",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:     "tone sandhi bu2 before 4th tone",
			sentence: "不是",
			answer:   "bu2 shi4",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:     "third tone sandhi ni2 hao3",
			sentence: "你好",
			answer:   "ni2 hao3",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:     "erhua compact nar3",
			sentence: "我去哪儿",
			answer:   "wo3 qu4 nar3",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:     "erhua separated na3 er5",
			sentence: "我去哪儿",
			answer:   "wo3 qu4 na3 er5",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:     "erhua yi4 dianr3 without spaces",
			sentence: "一点儿",
			answer:   "yi4dianr3",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:         "reject toneless pinyin",
			sentence:     "我想去",
			answer:       "wo xiang qu",
			wantOK:       false,
			wantMode:     "pinyin",
			wantContains: "números dos tons",
		},
		{
			name:     "third tone sandhi in phrase wo2 xiang3 qu4",
			sentence: "我想去",
			answer:   "wo2 xiang3 qu4",
			wantOK:   true,
			wantMode: "pinyin",
		},
		{
			name:        "wrong tone detection",
			sentence:    "我想去",
			answer:      "wo4 xiang3 qu4",
			wantOK:      false,
			wantMode:    "pinyin",
			wantStatus0: "wrong_tone",
		},
		{
			name:     "direct hanzi typing ignoring punctuation",
			sentence: "我想去。",
			answer:   "我想去",
			wantOK:   true,
			wantMode: "hanzi",
		},
		{
			name:        "direct hanzi mismatch",
			sentence:    "我想去",
			answer:      "我听去",
			wantOK:      false,
			wantMode:    "hanzi",
			wantStatus0: "ok",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := CheckTypingAnswer(tc.sentence, tc.answer, eng, nil)
			if got.Correct != tc.wantOK {
				t.Fatalf("Correct = %v, want %v (res=%+v)", got.Correct, tc.wantOK, got)
			}
			if got.InputMode != tc.wantMode {
				t.Fatalf("InputMode = %q, want %q", got.InputMode, tc.wantMode)
			}
			if tc.wantStatus0 != "" && (len(got.Diff) == 0 || got.Diff[0].Status != tc.wantStatus0) {
				t.Fatalf("Diff[0] = %+v, want status %q", got.Diff, tc.wantStatus0)
			}
			if tc.wantContains != "" && !containsFold(got.FeedbackPT, tc.wantContains) {
				t.Fatalf("FeedbackPT = %q, want substring %q", got.FeedbackPT, tc.wantContains)
			}
		})
	}
}

func containsFold(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && stringContains(s, sub))
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
