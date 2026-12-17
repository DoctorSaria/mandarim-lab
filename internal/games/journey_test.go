package games

import (
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func TestBuildJourneySessionProgressiveAndCooldown(t *testing.T) {
	t.Parallel()

	eng := dictionary.NewEngine(
		[]domain.Hanzi{
			{Literal: "我", PinyinReadings: []string{"wǒ"}, MeaningsEN: []string{"I"}},
			{Literal: "今", PinyinReadings: []string{"jīn"}, MeaningsEN: []string{"today"}},
			{Literal: "天", PinyinReadings: []string{"tiān"}, MeaningsEN: []string{"day"}},
			{Literal: "去", PinyinReadings: []string{"qù"}, MeaningsEN: []string{"go"}},
			{Literal: "学", PinyinReadings: []string{"xué"}, MeaningsEN: []string{"study"}},
			{Literal: "校", PinyinReadings: []string{"xiào"}, MeaningsEN: []string{"school"}},
			{Literal: "喝", PinyinReadings: []string{"hē"}, MeaningsEN: []string{"drink"}},
			{Literal: "茶", PinyinReadings: []string{"chá"}, MeaningsEN: []string{"tea"}},
			{Literal: "买", PinyinReadings: []string{"mǎi"}, MeaningsEN: []string{"buy"}},
			{Literal: "书", PinyinReadings: []string{"shū"}, MeaningsEN: []string{"book"}},
			{Literal: "新", PinyinReadings: []string{"xīn"}, MeaningsEN: []string{"new"}},
			{Literal: "词", PinyinReadings: []string{"cí"}, MeaningsEN: []string{"word"}},
		},
		[]domain.VocabItem{
			{ID: "v1", Simplified: "今天", Pinyin: "jīntiān", PoSTags: []string{"时"}, MeaningsEN: []string{"today"}},
			{ID: "v2", Simplified: "学校", Pinyin: "xuéxiào", PoSTags: []string{"名"}, MeaningsEN: []string{"school"}},
			{ID: "v3", Simplified: "喝茶", Pinyin: "hēchá", PoSTags: []string{"动"}, MeaningsEN: []string{"drink tea"}},
			{ID: "v4", Simplified: "买书", Pinyin: "mǎishū", PoSTags: []string{"动"}, MeaningsEN: []string{"buy books"}},
			{ID: "v5", Simplified: "新词", Pinyin: "xīncí", PoSTags: []string{"名"}, MeaningsEN: []string{"new word"}},
		},
		nil,
	)

	known := &dictionary.UserKnownSnapshot{
		Hanzi: map[string]dictionary.CardSummary{
			"我": {CardID: "1", State: domain.FSRSStateReview, Reps: 5, Stability: 12},
			"今": {CardID: "2", State: domain.FSRSStateReview, Reps: 4, Stability: 10},
			"天": {CardID: "3", State: domain.FSRSStateReview, Reps: 4, Stability: 10},
			"去": {CardID: "4", State: domain.FSRSStateReview, Reps: 3, Stability: 8},
			"学": {CardID: "5", State: domain.FSRSStateReview, Reps: 3, Stability: 8},
			"校": {CardID: "6", State: domain.FSRSStateReview, Reps: 3, Stability: 8},
			"喝": {CardID: "7", State: domain.FSRSStateReview, Reps: 3, Stability: 8},
		},
		VocabBySimplified:     make(map[string]dictionary.CardSummary),
		VocabByID:             make(map[string]dictionary.CardSummary),
		EnforceHanziFirstGate: true,
		HanziUnlockMinStab:    1.0,
	}

	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	candidates := []supabase.GameCandidateSentence{
		// Too short (<4 tokens) -> should be filtered out for tatoeba!
		{
			ExampleSentence: supabase.ExampleSentence{TatoebaID: 1, ChineseText: "我也去。", TranslationPT: "Eu também vou."},
			SentenceKey:     "tat:1",
			Source:          "tatoeba",
		},
		// Untranslated mined/game_ocr dump -> must be discarded!
		{
			ExampleSentence: supabase.ExampleSentence{ChineseText: "我今天去学校喝茶。"},
			SentenceKey:     "mined:untranslated",
			Source:          "mined",
		},
		// Oversized menu dump (>9 tokens) -> must be discarded!
		{
			ExampleSentence: supabase.ExampleSentence{TatoebaID: 99, ChineseText: "我今天去学校喝茶买书学新词我今天去。", TranslationPT: "Frase gigante de menu."},
			SentenceKey:     "tat:99",
			Source:          "tatoeba",
		},
		// Recently passed -> cooldown should push it behind fresh ones
		{
			ExampleSentence: supabase.ExampleSentence{TatoebaID: 2, ChineseText: "我今天去学校喝。", TranslationPT: "Hoje eu vou à escola beber."},
			SentenceKey:     "tat:2",
			Source:          "tatoeba",
			Progress:        supabase.SentenceProgressRecord{PassCount: 1, SeenCount: 1, LastSeenAt: now.Add(-1 * time.Hour)},
		},
		// Fresh expansion i+1 sentence (has 茶 and 书 unknown)
		{
			ExampleSentence: supabase.ExampleSentence{TatoebaID: 3, ChineseText: "我今天去学校喝茶买书。", TranslationPT: "Hoje eu vou à escola tomar chá e comprar livros."},
			SentenceKey:     "tat:3",
			Source:          "tatoeba",
		},
		// Fresh consolidation sentence (100% known)
		{
			ExampleSentence: supabase.ExampleSentence{TatoebaID: 4, ChineseText: "我今天去学校学今天。", TranslationPT: "Hoje vou à escola."},
			SentenceKey:     "tat:4",
			Source:          "tatoeba",
		},
		// Custom user sentence (allowed even with 2+ tokens)
		{
			ExampleSentence: supabase.ExampleSentence{ChineseText: "学新词。", TranslationPT: "Aprender palavras novas."},
			SentenceKey:     "custom:c1",
			Source:          "custom",
			SourceNote:      "Internet",
		},
	}

	sess := BuildJourneySession(candidates, eng, known, JourneyOptions{
		Format: FormatMixed,
		Track:  TrackAuto,
		Count:  4,
		Seed:   99,
		Now:    now,
	})

	if len(sess.Questions) != 4 {
		t.Fatalf("expected 4 questions (filtered short tatoeba), got %d", len(sess.Questions))
	}

	var sawShort, sawUntranslated, sawOversized, sawCustom, sawExpansion bool
	var typesSeen = make(map[string]int)
	for _, q := range sess.Questions {
		if q.SentenceKey == "tat:1" {
			sawShort = true
		}
		if q.SentenceKey == "mined:untranslated" {
			sawUntranslated = true
		}
		if q.SentenceKey == "tat:99" {
			sawOversized = true
		}
		if q.SentenceKey == "custom:c1" {
			sawCustom = true
		}
		if q.SentenceKey == "tat:3" {
			sawExpansion = true
			if len(q.FullTokens) == 0 {
				t.Fatalf("expected FullTokens for in-game mining on %+v", q)
			}
			if q.ChallengeType == ChallengeAssemble {
				hasDistractor := false
				for _, ch := range q.ShuffledChips {
					if ch.IsDistractor {
						hasDistractor = true
						break
					}
				}
				if !hasDistractor {
					t.Fatalf("expected distractor chip in assemble challenge")
				}
			}
		}
		typesSeen[q.ChallengeType]++
	}

	if sawShort || sawUntranslated || sawOversized {
		t.Fatalf("filtered invalid sentences should be excluded (short=%v untranslated=%v oversized=%v)", sawShort, sawUntranslated, sawOversized)
	}
	if !sawCustom || !sawExpansion {
		t.Fatalf("expected custom and fresh expansion sentences to be included (custom=%v expansion=%v)", sawCustom, sawExpansion)
	}
	if typesSeen[ChallengeAssemble] == 0 || typesSeen[ChallengeCloze] == 0 || typesSeen[ChallengeTyping] == 0 {
		t.Fatalf("expected mixed session to include assemble, cloze, and typing, got %+v", typesSeen)
	}
	// Cooldown tat:2 should be last when 3 fresh sentences precede it
	if sess.Questions[len(sess.Questions)-1].SentenceKey != "tat:2" {
		t.Fatalf("expected cooldown sentence tat:2 to be ordered after fresh sentences, got order: %v",
			[]string{sess.Questions[0].SentenceKey, sess.Questions[1].SentenceKey, sess.Questions[2].SentenceKey, sess.Questions[3].SentenceKey})
	}
}
