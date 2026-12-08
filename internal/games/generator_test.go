package games

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func TestGameSessionGenerators(t *testing.T) {
	t.Parallel()

	eng := dictionary.NewEngine(
		[]domain.Hanzi{
			{Literal: "我", PinyinReadings: []string{"wǒ"}, MeaningsEN: []string{"I"}, HSKLevelMin: 1, IsStandaloneWord: true},
			{Literal: "买", PinyinReadings: []string{"mǎi"}, MeaningsEN: []string{"to buy"}, HSKLevelMin: 1, IsStandaloneWord: true},
			{Literal: "卖", PinyinReadings: []string{"mài"}, MeaningsEN: []string{"to sell"}, HSKLevelMin: 2, IsStandaloneWord: true},
			{Literal: "书", PinyinReadings: []string{"shū"}, MeaningsEN: []string{"book"}, HSKLevelMin: 1, IsStandaloneWord: true},
		},
		[]domain.VocabItem{
			{ID: "v1", Simplified: "喜欢", Pinyin: "xǐhuan", PoSTags: []string{"动"}, MeaningsEN: []string{"to like"}, HSKLevelMin: 1},
		},
		nil,
	)

	t.Run("sentence_builder", func(t *testing.T) {
		sess := BuildSentenceBuilderSession([]supabase.ExampleSentence{
			{TatoebaID: 10, ChineseText: "我喜欢买书。", PinyinText: "Wǒ xǐhuan mǎi shū.", TranslationPT: "Eu gosto de comprar livros.", KnownPercent: 100},
		}, eng, nil, 5, 42)
		if len(sess.Questions) != 1 {
			t.Fatalf("expected 1 sentence question, got %d", len(sess.Questions))
		}
		q := sess.Questions[0]
		if q.AnswerText != "我喜欢买书" || len(q.ShuffledChips) != 4 {
			t.Fatalf("unexpected sentence builder question: %+v", q)
		}
	})

	t.Run("audio_confusables", func(t *testing.T) {
		confs := map[string][]dictionary.ConfusableHint{
			"买": {{Literal: "卖", Pinyin: "mài", Meaning: "to sell", NotePT: "买 comprar vs 卖 vender (+十 no topo)"}},
		}
		items := []AudioQuizItem{
			{Literal: "买", Pinyin: "mǎi", Meaning: "to buy", AudioURL: "/media/cmn/cmn-买.mp3"},
			{Literal: "我", Pinyin: "wǒ", Meaning: "I"},
			{Literal: "书", Pinyin: "shū", Meaning: "book"},
		}
		sess := BuildAudioConfusablesSession(items, confs, eng, 5, 7)
		if len(sess.Questions) < 2 {
			t.Fatalf("expected >= 2 audio questions, got %d", len(sess.Questions))
		}
		for _, q := range sess.Questions {
			if q.AnswerIdx < 0 || q.AnswerIdx >= len(q.Options) {
				t.Fatalf("invalid answer index in %+v", q)
			}
			if q.Options[q.AnswerIdx].Label != q.AnswerText {
				t.Fatalf("answer label mismatch: %+v", q)
			}
		}
	})

	t.Run("radical_sprint", func(t *testing.T) {
		rads := []supabase.RadicalSummary{
			{Radical: "水", KangxiNumber: 85, Variants: []string{"氵"}, StrokeCount: 4, Pinyin: "shuǐ", NamePT: "Água", MeaningPT: "água"},
			{Radical: "手", KangxiNumber: 64, Variants: []string{"扌"}, StrokeCount: 4, Pinyin: "shǒu", NamePT: "Mão", MeaningPT: "mão"},
			{Radical: "心", KangxiNumber: 61, Variants: []string{"忄"}, StrokeCount: 4, Pinyin: "xīn", NamePT: "Coração", MeaningPT: "coração"},
			{Radical: "火", KangxiNumber: 86, Variants: []string{"灬"}, StrokeCount: 4, Pinyin: "huǒ", NamePT: "Fogo", MeaningPT: "fogo"},
		}
		sess := BuildRadicalSprintSession(rads, 4, 9)
		if len(sess.Questions) != 4 {
			t.Fatalf("expected 4 radical sprint questions, got %d", len(sess.Questions))
		}
		for _, q := range sess.Questions {
			if q.Options[q.AnswerIdx].Label != q.AnswerText {
				t.Fatalf("answer mismatch in radical sprint: %+v", q)
			}
		}
	})
}
