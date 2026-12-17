package dictionary

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestToSimplifiedSentencesAndGuards(t *testing.T) {
	eng := NewEngine(
		[]domain.Hanzi{
			{Literal: "着", Traditional: "著", PinyinReadings: []string{"zhe"}},
			{Literal: "书", Traditional: "書", PinyinReadings: []string{"shū"}},
		},
		[]domain.VocabItem{
			{ID: "v-xihuan", Simplified: "喜欢", Traditional: "喜歡", Pinyin: "xǐ huan"},
			{ID: "v-fazhan", Simplified: "发展", Traditional: "發展", Pinyin: "fā zhǎn"},
			{ID: "v-qiye", Simplified: "企业", Traditional: "企業", Pinyin: "qǐ yè"},
			{ID: "v-xuexi", Simplified: "学习", Traditional: "學習", Pinyin: "xué xí"},
		},
		[]domain.CedictEntry{
			{Simplified: "图书馆", Traditional: "圖書館", PinyinMarks: "tú shū guǎn", PinyinNumbered: "tu2 shu1 guan3"},
			{Simplified: "著名", Traditional: "著名", PinyinMarks: "zhù míng", PinyinNumbered: "zhu4 ming2"},
			{Simplified: "环境", Traditional: "環境", PinyinMarks: "huán jìng", PinyinNumbered: "huan2 jing4"},
		},
	)

	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "tatoeba traditional sentence",
			in:   "這是我最喜歡的書。",
			want: "这是我最喜欢的书。",
		},
		{
			name: "traditional question with cedict word",
			in:   "你什麼時候來圖書館？",
			want: "你什么时候来图书馆？",
		},
		{
			name: "traditional environment and clean",
			in:   "這裡的環境很乾淨。",
			want: "这里的环境很干净。",
		},
		{
			name: "aspect particle zhe converted",
			in:   "他看著窗外說著話。",
			want: "他看着窗外说着话。",
		},
		{
			name: "identity guards protect zhu4 in simplified words",
			in:   "這是一本著名的著作。",
			want: "这是一本著名的著作。",
		},
		{
			name: "vocabs and cedict phrases converted",
			in:   "企業發展需要學習。",
			want: "企业发展需要学习。",
		},
		{
			name: "qiankun and huanghou preserved",
			in:   "乾坤與皇后。",
			want: "乾坤与皇后。",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := eng.ToSimplified(tc.in)
			if got != tc.want {
				t.Fatalf("ToSimplified(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
