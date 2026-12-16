package reader

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestAnalyzeGradedReaderIPlusOne(t *testing.T) {
	eng := dictionary.NewEngine(
		[]domain.Hanzi{
			{Literal: "我", PinyinReadings: []string{"wǒ"}, MeaningsEN: []string{"I; me"}, HSKLevelMin: 1, Radical: "戈"},
			{Literal: "学", PinyinReadings: []string{"xué"}, MeaningsEN: []string{"study"}, HSKLevelMin: 1, Radical: "子"},
			{Literal: "习", PinyinReadings: []string{"xí"}, MeaningsEN: []string{"practice"}, HSKLevelMin: 1, Radical: "乙"},
			{Literal: "中", PinyinReadings: []string{"zhōng"}, MeaningsEN: []string{"middle"}, HSKLevelMin: 1, Radical: "丨"},
			{Literal: "文", PinyinReadings: []string{"wén"}, MeaningsEN: []string{"language"}, HSKLevelMin: 1, Radical: "文"},
			{Literal: "茶", PinyinReadings: []string{"chá"}, MeaningsEN: []string{"tea"}, HSKLevelMin: 1, Radical: "艹"},
		},
		[]domain.VocabItem{
			{Simplified: "我", Traditional: "我", Pinyin: "wǒ", MeaningsEN: []string{"I"}, PoSTags: []string{"代"}, HSKLevelMin: 1},
			{Simplified: "学习", Traditional: "學習", Pinyin: "xuéxí", MeaningsEN: []string{"to study"}, PoSTags: []string{"动"}, HSKLevelMin: 1},
			{Simplified: "中文", Traditional: "中文", Pinyin: "zhōngwén", MeaningsEN: []string{"Chinese"}, PoSTags: []string{"名"}, HSKLevelMin: 1},
		},
		nil,
	)

	known := &dictionary.UserKnownSnapshot{
		Hanzi: map[string]dictionary.CardSummary{
			"我": {CardID: "c-wo", State: domain.FSRSStateReview, Reps: 4, Stability: 10.0},
			"学": {CardID: "c-xue", State: domain.FSRSStateReview, Reps: 3, Stability: 4.0, Lapses: 4}, // Leech!
			"习": {CardID: "c-xi", State: domain.FSRSStateReview, Reps: 2, Stability: 3.0},
			"中": {CardID: "c-zhong", State: domain.FSRSStateLearning, Reps: 1, Stability: 0.5}, // InQueue, not ready yet
		},
		VocabBySimplified:     make(map[string]dictionary.CardSummary),
		VocabByID:             make(map[string]dictionary.CardSummary),
		EnforceHanziFirstGate: true,
		HanziUnlockMinStab:    1.0,
	}

	text := "我学习中文。我也喝茶，茶真好！"
	res := Analyze("Teste Leitura", text, eng, known)

	if len(res.Paragraphs) != 1 {
		t.Fatalf("expected 1 paragraph, got %d", len(res.Paragraphs))
	}
	if res.UniqueLeeches != 1 {
		t.Fatalf("expected 1 unique leech (学), got %d", res.UniqueLeeches)
	}
	// 茶 appears twice and is not in queue; 文 appears once and is not in queue; 中 is in queue.
	if len(res.StudyPlan) == 0 || res.StudyPlan[0].Literal != "茶" || res.StudyPlan[0].Occurrences != 2 {
		t.Fatalf("expected top study plan hanzi to be 茶 (2x), got %+v", res.StudyPlan)
	}
	last := res.StudyPlan[len(res.StudyPlan)-1]
	if last.Literal != "中" || !last.InQueue {
		t.Fatalf("expected InQueue hanzi 中 to sort after new hanzi, got %+v", last)
	}

	var sawWo, sawXueXi bool
	for _, tok := range res.Paragraphs[0] {
		switch tok.Text {
		case "我":
			if !sawWo {
				sawWo = true
				if tok.SRSClass != "known" || tok.ShowSmartPinyin {
					t.Fatalf("expected 我 to be known with smart pinyin hidden, got %+v", tok)
				}
				if tok.Sentence != "我学习中文。" {
					t.Fatalf("unexpected sentence context for first 我: %q", tok.Sentence)
				}
			} else if tok.Sentence != "我也喝茶，茶真好！" {
				t.Fatalf("unexpected sentence context for second 我: %q", tok.Sentence)
			}
		case "学习":
			sawXueXi = true
			if tok.SRSClass != "leech" || !tok.ShowSmartPinyin || tok.GrammarClass != "verb" {
				t.Fatalf("expected 学习 to be leech + smart pinyin visible + verb, got %+v", tok)
			}
		}
	}
	if !sawWo || !sawXueXi {
		t.Fatalf("missing expected tokens in paragraph: %+v", res.Paragraphs[0])
	}
}
