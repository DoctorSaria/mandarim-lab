package coverage

import (
	"testing"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestDefaultCorpusIntegrity(t *testing.T) {
	idx := Default()
	if len(idx.hanzi) < 1000 {
		t.Fatalf("esperava >= 1000 hanzi no corpus, obtive %d", len(idx.hanzi))
	}
	if len(idx.words) < 2000 {
		t.Fatalf("esperava >= 2000 palavras no corpus, obtive %d", len(idx.words))
	}
	if idx.hMaxPct <= 90 || idx.hMaxPct >= 100 {
		t.Fatalf("hMaxPct fora da faixa assintótica esperada (90..100): %.2f", idx.hMaxPct)
	}
	if idx.wMaxPct <= 85 || idx.wMaxPct >= 100 {
		t.Fatalf("wMaxPct fora da faixa assintótica esperada (85..100): %.2f", idx.wMaxPct)
	}

	for i := 1; i < len(idx.hanzi); i++ {
		if idx.hanzi[i].Rank != idx.hanzi[i-1].Rank+1 {
			t.Fatalf("ranks de hanzi fora de ordem na posição %d", i)
		}
		if idx.hanzi[i].Count > idx.hanzi[i-1].Count {
			t.Fatalf("contagens de hanzi não estão decrescentes na posição %d", i)
		}
	}

	cases := []struct {
		name    string
		literal string
		maxRank int
		minPct  float64
	}{
		{"wo", "我", 3, 2.0},
		{"de", "的", 5, 2.0},
		{"le", "了", 10, 1.0},
		{"shi", "是", 10, 1.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, ok := idx.HanziInfo(tc.literal)
			if !ok {
				t.Fatalf("hanzi %q não encontrado", tc.literal)
			}
			if info.Rank > tc.maxRank {
				t.Errorf("%q rank=%d, esperava <= %d", tc.literal, info.Rank, tc.maxRank)
			}
			if info.SharePct < tc.minPct {
				t.Errorf("%q share=%.3f%%, esperava >= %.2f%%", tc.literal, info.SharePct, tc.minPct)
			}
		})
	}
}

func TestEvaluateNilSnapshot(t *testing.T) {
	rep := Default().Evaluate(nil, nil)
	if rep.HanziKnownPct != 0 || rep.WordKnownPct != 0 {
		t.Fatalf("snapshot vazio deveria retornar 0%%, obtive hanzi=%.2f word=%.2f", rep.HanziKnownPct, rep.WordKnownPct)
	}
	if len(rep.TopMissingHanzi) != maxMissingItems {
		t.Errorf("esperava %d TopMissingHanzi, obtive %d", maxMissingItems, len(rep.TopMissingHanzi))
	}
	if len(rep.TopMissingWords) != maxMissingItems {
		t.Errorf("esperava %d TopMissingWords, obtive %d", maxMissingItems, len(rep.TopMissingWords))
	}
	if len(rep.HanziMilestones) == 0 || rep.HanziNextMilestone == nil {
		t.Fatalf("esperava marcos populados e próximo marco definido")
	}
	if len(rep.HanziBands) == 0 || len(rep.WordBands) == 0 {
		t.Fatalf("esperava faixas de frequência populadas")
	}
	if len(rep.HanziCurve) < 5 || len(rep.WordCurve) < 5 {
		t.Fatalf("esperava curva Zipf com >= 5 pontos")
	}
	if rep.HanziNext10GainPct <= 0 || rep.WordNext10GainPct <= 0 {
		t.Fatalf("esperava ganho dos próximos 10 itens > 0")
	}
}

func TestEvaluateMasteryAndSingleCharWordCredit(t *testing.T) {
	snap := &dictionary.UserKnownSnapshot{
		HanziUnlockMinStab: 1.0,
		Hanzi: map[string]dictionary.CardSummary{
			"我": {State: domain.FSRSStateReview, Reps: 5, Stability: 10.0}, // known
			"的": {State: domain.FSRSStateReview, Reps: 4, Stability: 5.0},  // known
			"了": {State: domain.FSRSStateLearning, Reps: 1, Stability: 0.4}, // learning
			"你": {State: domain.FSRSStateNew, Reps: 0, Stability: 0.0},      // new
		},
		VocabBySimplified: map[string]dictionary.CardSummary{
			"我们": {State: domain.FSRSStateReview, Reps: 3, Stability: 2.0}, // known
		},
	}

	rep := Default().Evaluate(snap, nil)
	if rep.HanziKnownCount != 2 {
		t.Errorf("HanziKnownCount=%d, esperava 2", rep.HanziKnownCount)
	}
	if rep.HanziLearningCount != 1 {
		t.Errorf("HanziLearningCount=%d, esperava 1", rep.HanziLearningCount)
	}
	// Single-char words 我 and 的 should also be credited via snap.Hanzi, plus 我们 from VocabBySimplified
	if rep.WordKnownCount != 3 {
		t.Errorf("WordKnownCount=%d, esperava 3 (我, 的, 我们)", rep.WordKnownCount)
	}
	if rep.WordLearningCount != 1 {
		t.Errorf("WordLearningCount=%d, esperava 1 (了)", rep.WordLearningCount)
	}
	if rep.HanziKnownPct <= 7.0 {
		t.Errorf("我+的 deveria somar > 7%% de hanzi, obtive %.2f%%", rep.HanziKnownPct)
	}
	if rep.WordKnownPct <= 9.0 {
		t.Errorf("我+的+我们 deveria somar > 9%% de palavras, obtive %.2f%%", rep.WordKnownPct)
	}
	if len(rep.TopKnownHanzi) != 2 {
		t.Errorf("TopKnownHanzi len=%d, esperava 2", len(rep.TopKnownHanzi))
	}
	// TopMissingHanzi should NOT include 我 or 的
	for _, m := range rep.TopMissingHanzi {
		if m.Text == "我" || m.Text == "的" {
			t.Errorf("hanzi dominado %q apareceu em TopMissingHanzi", m.Text)
		}
	}
	if rep.HanziNextMilestone == nil || rep.HanziNextMilestone.ItemsNeeded <= 0 {
		t.Errorf("esperava ItemsNeeded > 0 para próximo marco de Hanzi, obtive %+v", rep.HanziNextMilestone)
	}
}

func TestAllHanziRanksAndProfiles(t *testing.T) {
	ranks := Default().AllHanziRanks()
	if len(ranks) < 1000 {
		t.Fatalf("esperava >= 1000 ranks, obtive %d", len(ranks))
	}
	if ranks["我"] != 1 {
		t.Errorf("esperava rank #1 para 我, obtive %d", ranks["我"])
	}

	gen := Default().EvaluateWithProfile(nil, nil, "general", nil)
	formal := Default().EvaluateWithProfile(nil, nil, "formal", nil)
	games := Default().EvaluateWithProfile(nil, nil, "games", []string{"战斗开始！快使用技能保护队友！技能冷却中，胜利就在眼前。"})

	if gen.Profile != "general" || formal.Profile != "formal" || games.Profile != "games" {
		t.Fatalf("perfis incorretos: %q %q %q", gen.Profile, formal.Profile, games.Profile)
	}
	// Formal profile downweights 我 so its share must be lower than general.
	if formal.TopMissingHanzi[0].Text == "我" && formal.TopMissingHanzi[0].SharePct >= gen.TopMissingHanzi[0].SharePct {
		t.Errorf("perfil formal deveria atenuar 我 (general=%.3f formal=%.3f)", gen.TopMissingHanzi[0].SharePct, formal.TopMissingHanzi[0].SharePct)
	}
	// Games profile with custom text mentioning 技能/战斗 should boost them dramatically.
	gWord, _ := Default().WordInfo("技能")
	foundSkill := false
	for _, w := range games.TopMissingWords {
		if w.Text == "技能" || w.Text == "战斗" {
			foundSkill = true
			if w.Rank >= gWord.Rank {
				t.Errorf("rank de %s deveria melhorar no perfil games (antes=%d depois=%d)", w.Text, gWord.Rank, w.Rank)
			}
			break
		}
	}
	if !foundSkill {
		t.Log("top 5 games words:", games.TopMissingWords[:5])
		// Check directly via buildProfileEntries
		entries, _ := Default().buildProfileEntries("words", "games", []string{"战斗开始！快使用技能保护队友！技能冷却中，胜利就在眼前。"}, nil)
		rankSkill := 0
		for _, e := range entries {
			if e.Text == "技能" {
				rankSkill = e.Rank
				break
			}
		}
		if rankSkill == 0 || rankSkill >= gWord.Rank/4 {
			t.Errorf("esperava rank de 技能 muito melhor no perfil games (general=%d games=%d)", gWord.Rank, rankSkill)
		}
	}
}
