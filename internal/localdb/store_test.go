package localdb

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/srs"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func seedTestLocalStore(t *testing.T) (*Store, *dictionary.Engine, string) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open localdb: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	userID := "11111111-1111-4111-8111-111111111111"
	nowStr := formatTimeUTC(time.Now().UTC())

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO user_settings (user_id, enabled_hanzi_facets, enabled_vocab_facets, updated_at)
		VALUES (?, '["meaning"]', '["meaning"]', ?)
	`, userID, nowStr)
	if err != nil {
		t.Fatal(err)
	}

	hanziSeed := []domain.Hanzi{
		{Literal: "发", PinyinReadings: []string{"fā"}, MeaningsEN: []string{"send out"}, Radical: "又", StrokeCount: 5, HSKLevelMin: 3, IsStandaloneWord: true},
		{Literal: "展", PinyinReadings: []string{"zhǎn"}, MeaningsEN: []string{"expand"}, Radical: "尸", StrokeCount: 10, HSKLevelMin: 3, IsStandaloneWord: false},
		{Literal: "水", PinyinReadings: []string{"shuǐ"}, MeaningsEN: []string{"water"}, Radical: "水", StrokeCount: 4, HSKLevelMin: 1, IsStandaloneWord: true},
		{Literal: "河", PinyinReadings: []string{"hé"}, MeaningsEN: []string{"river"}, Radical: "氵", StrokeCount: 8, HSKLevelMin: 3, IsStandaloneWord: true},
		{Literal: "我", PinyinReadings: []string{"wǒ"}, MeaningsEN: []string{"I", "me"}, Radical: "戈", StrokeCount: 7, HSKLevelMin: 1, IsStandaloneWord: true},
		{Literal: "找", PinyinReadings: []string{"zhǎo"}, MeaningsEN: []string{"look for"}, Radical: "扌", StrokeCount: 7, HSKLevelMin: 1, IsStandaloneWord: true},
	}
	for _, h := range hanziSeed {
		_, err := st.DB().ExecContext(ctx, `
			INSERT INTO hanzi (
				literal, traditional, pinyin_readings, meanings_en, radical,
				stroke_count, hsk_level_min, is_standalone_word
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, h.Literal, h.Literal, marshalJSONString(h.PinyinReadings), marshalJSONString(h.MeaningsEN),
			h.Radical, h.StrokeCount, h.HSKLevelMin, boolToInt(h.IsStandaloneWord))
		if err != nil {
			t.Fatal(err)
		}
	}

	vocabID := "22222222-2222-4222-8222-222222222222"
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO vocab_items (id, simplified, traditional, pinyin, pinyin_numbered, pos_tags, meanings_en, hsk_level_min)
		VALUES (?, '发展', '發展', 'fāzhǎn', 'fa1 zhan3', '["动"]', '["development"]', 3)
	`, vocabID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO vocab_hanzi_map (vocab_id, position, hanzi_char) VALUES (?, 0, '发'), (?, 1, '展')
	`, vocabID, vocabID)
	if err != nil {
		t.Fatal(err)
	}

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO radicals (radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt)
		VALUES ('水', 85, '["氵","氺"]', 4, 'shuǐ', 'Água', 'água, rio')
	`)
	if err != nil {
		t.Fatal(err)
	}

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO corpus_sentences (tatoeba_id, chinese_text, pinyin_text, translation_pt, translation_en, hanzi_chars, char_len, hsk_max_level)
		VALUES (1001, '我喝水。', 'wǒ hē shuǐ.', 'Eu bebo água.', 'I drink water.', '["我","喝","水"]', 4, 1)
	`)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range []string{"我", "喝", "水"} {
		if _, err := st.DB().ExecContext(ctx, `INSERT INTO corpus_sentence_hanzi (hanzi_char, tatoeba_id) VALUES (?, 1001)`, ch); err != nil {
			t.Fatal(err)
		}
	}

	hList, vList, cList, err := st.LoadEngineData(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	engine := dictionary.NewEngine(hList, vList, cList)
	return st, engine, userID
}

func TestLocalStoreOfflineLifecycleAndOutbox(t *testing.T) {
	ctx := context.Background()
	st, engine, userID := seedTestLocalStore(t)

	ok, err := st.HasCatalog(ctx)
	if err != nil || !ok {
		t.Fatalf("HasCatalog = (%v, %v), want true", ok, err)
	}

	// 1. Mine vocab with Hanzi-First gate enabled -> queues 发展 + 发 + 展
	mineRes, err := st.MineVocab(ctx, userID, supabase.MineVocabRequest{
		Simplified:   "发展",
		SentenceText: "中国发展很快。",
		SourceType:   "web_extension",
	}, engine)
	if err != nil {
		t.Fatalf("MineVocab: %v", err)
	}
	if len(mineRes.EnqueuedHanzi) != 2 {
		t.Fatalf("expected 2 enqueued hanzi, got %v", mineRes.EnqueuedHanzi)
	}

	pending, err := st.PendingSyncCount(ctx)
	if err != nil || pending < 3 {
		t.Fatalf("PendingSyncCount = %d, err = %v", pending, err)
	}

	// 2. Dashboard reflects gated vocab (2 new hanzi, 1 gated vocab)
	stats, err := st.GetDashboardStats(ctx, userID)
	if err != nil {
		t.Fatalf("GetDashboardStats: %v", err)
	}
	if stats.HanziNew != 2 || stats.VocabNewGated != 1 || stats.VocabNewEligible != 0 {
		t.Fatalf("unexpected Hanzi-First stats: %+v", stats)
	}

	// 3. GetNextStudyCard returns Hanzi before gated Vocab, and SubmitCardReview advances it
	sc, err := st.GetNextStudyCard(ctx, userID, "all", engine)
	if err != nil || sc == nil || sc.Card.SubjectType != domain.CardSubjectHanzi {
		t.Fatalf("expected Hanzi card first, got %+v (err=%v)", sc, err)
	}
	updated, err := st.SubmitCardReview(ctx, userID, sc.Card.ID, srs.RatingGood, 1200)
	if err != nil {
		t.Fatalf("SubmitCardReview: %v", err)
	}
	if updated.Reps != 1 {
		t.Fatalf("expected reps=1, got %d", updated.Reps)
	}

	// 4. Settings normalization + card listing + deletion queue outbox safely
	cfg := domain.DefaultUserSettings(userID)
	cfg.DesiredRetention = 0.92
	cfg.ShowTraditional = false
	if err := st.UpdateUserSettings(ctx, userID, cfg); err != nil {
		t.Fatalf("UpdateUserSettings: %v", err)
	}
	gotCfg, err := st.GetUserSettings(ctx, userID)
	if err != nil || gotCfg.DesiredRetention != 0.92 || gotCfg.ShowTraditional {
		t.Fatalf("unexpected GetUserSettings: %+v err=%v", gotCfg, err)
	}

	items, err := st.ListUserCards(ctx, userID, "", "all", 50)
	if err != nil || len(items) == 0 {
		t.Fatalf("ListUserCards failed: len=%d err=%v", len(items), err)
	}

	if _, err := st.DeleteCard(ctx, userID, sc.Card.ID); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
}

func TestLocalStoreEnrichQueries(t *testing.T) {
	ctx := context.Background()
	st, _, userID := seedTestLocalStore(t)

	// Radicals search + variant matching (氵 matches 河 under 水 #85)
	rads, err := st.ListRadicals(ctx, userID, "água", 0)
	if err != nil || len(rads) != 1 || rads[0].TotalHanzi != 2 {
		t.Fatalf("ListRadicals unexpected: %+v err=%v", rads, err)
	}
	detail, err := st.GetRadicalDetail(ctx, userID, "氵")
	if err != nil || detail.Summary.KangxiNumber != 85 || len(detail.HanziList) != 2 {
		t.Fatalf("GetRadicalDetail unexpected: %+v err=%v", detail, err)
	}
	unlocked, err := st.UnlockRadicalHanzi(ctx, userID, "水", 5)
	if err != nil || unlocked != 2 {
		t.Fatalf("UnlockRadicalHanzi = (%d, %v), want 2", unlocked, err)
	}

	// Confusables bidirectional
	if err := st.AddUserConfusable(ctx, userID, "我", "找", "找 tem radical de mão 扌"); err != nil {
		t.Fatalf("AddUserConfusable: %v", err)
	}
	cmap, err := st.LoadConfusablesMap(ctx, userID)
	if err != nil || len(cmap["我"]) != 1 || cmap["我"][0].Literal != "找" {
		t.Fatalf("LoadConfusablesMap unexpected: %+v err=%v", cmap, err)
	}

	// Tatoeba i+1 via inverted index
	snap, err := st.LoadUserKnownSnapshot(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	exs, err := st.FindIPlusOneSentences(ctx, "水", snap, 3)
	if err != nil || len(exs) != 1 || exs[0].TranslationPT != "Eu bebo água." {
		t.Fatalf("FindIPlusOneSentences unexpected: %+v err=%v", exs, err)
	}
}
