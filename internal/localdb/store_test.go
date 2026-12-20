package localdb

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/srs"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func TestProvisionalStudyReviewUsesOneSlotAndCommitsOnce(t *testing.T) {
	ctx := context.Background()
	st, engine, userID := seedTestLocalStore(t)
	cfg := domain.DefaultUserSettings(userID)
	cfg.DailyNewHanziLimit = 1
	if err := st.UpdateUserSettings(ctx, userID, cfg); err != nil {
		t.Fatal(err)
	}
	if count, _, err := st.UnlockHSKBatch(ctx, userID, 1, "hanzi", 2); err != nil || count != 2 {
		t.Fatalf("destrave = %d, %v", count, err)
	}
	first, err := st.GetNextStudyCard(ctx, userID, "hanzi", engine)
	if err != nil || first == nil {
		t.Fatalf("primeiro card = %+v, %v", first, err)
	}
	next, err := st.GetNextStudyCard(ctx, userID, "hanzi", engine, first.Card.ID)
	if err != nil || next != nil {
		t.Fatalf("a nota provisória deve reservar o último slot: %+v, %v", next, err)
	}
	again, err := st.GetNextStudyCard(ctx, userID, "hanzi", engine)
	if err != nil || again == nil || again.Card.ID != first.Card.ID || again.Card.Reps != 0 {
		t.Fatalf("prévia alterou o estado do card: %+v, %v", again, err)
	}
	attempt := domain.ReviewAttempt{ID: "cb7ed72b-c3d7-4f09-9656-8998b6e4ffc1", Version: first.Card.UpdatedAt}
	for i := 0; i < 2; i++ {
		saved, err := st.SubmitCardReview(ctx, userID, first.Card.ID, srs.RatingGood, 1000, attempt)
		if err != nil || saved.Reps != 1 {
			t.Fatalf("confirmação %d = %+v, %v", i, saved, err)
		}
	}
	attempt.ID = "98d12763-31bd-4141-8ac3-8f4e572df409"
	if _, err := st.SubmitCardReview(ctx, userID, first.Card.ID, srs.RatingEasy, 1000, attempt); !errors.Is(err, domain.ErrReviewConflict) {
		t.Fatalf("uma segunda nota da versão antiga deve falhar, recebeu %v", err)
	}
	var logs int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM review_logs WHERE card_id = ?`, first.Card.ID).Scan(&logs); err != nil || logs != 1 {
		t.Fatalf("histórico = %d, %v", logs, err)
	}
}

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

func TestLocalStoreReaderTextsAndFSRSAnalytics(t *testing.T) {
	ctx := context.Background()
	st, _, userID := seedTestLocalStore(t)

	// Reader texts CRUD
	saved, err := st.SaveReaderText(ctx, userID, "", "Diálogo 1", "今天喝水，明天学习。")
	if err != nil || saved.ID == "" || saved.CharCount == 0 {
		t.Fatalf("SaveReaderText failed: %+v err=%v", saved, err)
	}
	list, err := st.ListReaderTexts(ctx, userID, 10)
	if err != nil || len(list) != 1 || list[0].Title != "Diálogo 1" {
		t.Fatalf("ListReaderTexts unexpected: %+v err=%v", list, err)
	}
	got, err := st.GetReaderText(ctx, userID, saved.ID)
	if err != nil || got.Content != saved.Content {
		t.Fatalf("GetReaderText unexpected: %+v err=%v", got, err)
	}

	// Mine + review with Again (rating 1) and check DashboardStats FSRS analytics & Lapses in known snapshot
	if _, err := st.MineHanzi(ctx, userID, supabase.MineHanziRequest{Literal: "水"}, nil); err != nil {
		t.Fatalf("MineHanzi: %v", err)
	}
	sc, err := st.GetNextStudyCard(ctx, userID, "hanzi", nil)
	if err != nil || sc == nil {
		t.Fatalf("GetNextStudyCard: %v", err)
	}
	if _, err := st.SubmitCardReview(ctx, userID, sc.Card.ID, 1, 2200); err != nil {
		t.Fatalf("SubmitCardReview: %v", err)
	}

	dash, err := st.GetDashboardStats(ctx, userID)
	if err != nil {
		t.Fatalf("GetDashboardStats: %v", err)
	}
	if dash.FSRS.TotalReviewsWindow < 1 || !dash.FSRS.HasRetention7d {
		t.Fatalf("expected populated FSRS analytics in GetDashboardStats, got %+v", dash.FSRS)
	}
	snap, err := st.LoadUserKnownSnapshot(ctx, userID)
	if err != nil {
		t.Fatalf("LoadUserKnownSnapshot: %v", err)
	}
	if snap.Hanzi["水"].CardID == "" {
		t.Fatalf("expected 水 in UserKnownSnapshot, got %+v", snap.Hanzi)
	}

	if err := st.DeleteReaderText(ctx, userID, saved.ID); err != nil {
		t.Fatalf("DeleteReaderText: %v", err)
	}
	listAfter, err := st.ListReaderTexts(ctx, userID, 10)
	if err != nil || len(listAfter) != 0 {
		t.Fatalf("expected 0 reader texts after delete, got %d err=%v", len(listAfter), err)
	}
}

func TestLocalStoreProgressiveGamesAndCustomSentences(t *testing.T) {
	ctx := context.Background()
	st, _, userID := seedTestLocalStore(t)

	// Add custom internet sentence
	custom, err := st.AddCustomGameSentence(ctx, userID, "我喜欢喝水。", "Wǒ xǐhuan hē shuǐ.", "Eu gosto de beber água.", "Internet")
	if err != nil || custom.ID == "" {
		t.Fatalf("AddCustomGameSentence failed: %+v err=%v", custom, err)
	}
	customList, err := st.ListCustomGameSentences(ctx, userID, 20)
	if err != nil || len(customList) != 1 {
		t.Fatalf("ListCustomGameSentences unexpected: len=%d err=%v", len(customList), err)
	}

	// Record sentence mastery and check XP / Level progression
	prog, err := st.RecordGameSentenceResult(ctx, userID, "custom:"+custom.ID, "typing", true)
	if err != nil {
		t.Fatalf("RecordGameSentenceResult: %v", err)
	}
	if prog.MasteredCount != 1 || prog.TotalXP < 50 || prog.CustomCount != 1 {
		t.Fatalf("unexpected GameProgressSummary: %+v", prog)
	}

	snap, err := st.LoadUserKnownSnapshot(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	cands, err := st.ListProgressiveGameCandidates(ctx, userID, snap, "auto", 50)
	if err != nil || len(cands) == 0 {
		t.Fatalf("ListProgressiveGameCandidates failed: len=%d err=%v", len(cands), err)
	}
	if cands[0].Source != "custom" || cands[0].Progress.PassCount != 1 {
		t.Fatalf("expected custom candidate with progress first, got %+v", cands[0])
	}

	if err := st.DeleteCustomGameSentence(ctx, userID, custom.ID); err != nil {
		t.Fatalf("DeleteCustomGameSentence: %v", err)
	}
}

func TestMineVocabNoDuplicatesCatalogGuardAndStartupDedup(t *testing.T) {
	ctx := context.Background()
	st, engine, userID := seedTestLocalStore(t)

	// 1. First unlock creates 2 facet cards (meaning + audio) for 发展
	res1, err := st.MineVocab(ctx, userID, supabase.MineVocabRequest{
		Simplified:   "发展",
		SentenceText: "中国发展很快。",
		SourceType:   "manual",
	}, engine)
	if err != nil || res1.Created == 0 {
		t.Fatalf("first MineVocab failed: %+v err=%v", res1, err)
	}

	// 2. Second call with a DIFFERENT sentence must NOT create duplicate cards
	res2, err := st.MineVocab(ctx, userID, supabase.MineVocabRequest{
		Simplified:   "发展",
		SentenceText: "城市发展非常迅速。",
		SourceType:   "manual",
	}, engine)
	if err != nil {
		t.Fatalf("second MineVocab failed: %v", err)
	}
	if res2.Created != 0 {
		t.Fatalf("expected 0 new cards on second MineVocab, got Created=%d", res2.Created)
	}

	var vocabCardCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM cards WHERE user_id = ? AND subject_type = 'vocab'`, userID).Scan(&vocabCardCount); err != nil {
		t.Fatal(err)
	}
	if vocabCardCount != len(res1.CardIDs) {
		t.Fatalf("expected %d vocab cards without duplicates, got %d", len(res1.CardIDs), vocabCardCount)
	}

	// 3. Unrecognized string outside catalog is rejected when engine is present
	if _, err := st.MineVocab(ctx, userID, supabase.MineVocabRequest{
		Simplified: "龘靐齉",
	}, engine); err == nil {
		t.Fatalf("expected ErrNotFound for unrecognized out-of-catalog word")
	}

	// 4. Startup deduplicateFacetCards removes pre-existing duplicates (keeping highest reps)
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO cards (id, user_id, subject_type, hanzi_literal, vocab_id, sentence_id, facet, state, due_at, reps, stability, created_at, updated_at)
		VALUES ('dup-card-old', ?, 'vocab', '', ?, 'sent-extra', 'meaning', 'review', '2026-12-17T00:00:00Z', 5, 22.5, '2026-12-16T00:00:00Z', '2026-12-16T00:00:00Z')
	`, userID, res1.VocabID)
	if err != nil {
		t.Fatalf("insert synthetic duplicate: %v", err)
	}
	if err := st.deduplicateFacetCards(ctx); err != nil {
		t.Fatalf("deduplicateFacetCards: %v", err)
	}
	var meaningCount, maxReps int
	if err := st.DB().QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(MAX(reps), 0) FROM cards
		WHERE user_id = ? AND subject_type = 'vocab' AND vocab_id = ? AND facet = 'meaning'
	`, userID, res1.VocabID).Scan(&meaningCount, &maxReps); err != nil {
		t.Fatal(err)
	}
	if meaningCount != 1 || maxReps != 5 {
		t.Fatalf("expected 1 deduplicated meaning card keeping reps=5, got count=%d maxReps=%d", meaningCount, maxReps)
	}
}

func TestStudySeparatesAudioAndRetiresWriting(t *testing.T) {
	ctx := context.Background()
	st, engine, userID := seedTestLocalStore(t)
	cfg := domain.DefaultUserSettings(userID)
	cfg.EnforceHanziFirstGate = false
	cfg.DailyReviewLimit = 1
	if err := st.UpdateUserSettings(ctx, userID, cfg); err != nil {
		t.Fatal(err)
	}
	// Reproduce a database and a session created before writing was retired.
	now := formatTimeUTC(time.Now().UTC().Add(-time.Minute))
	_, err := st.DB().ExecContext(ctx, `
		UPDATE user_settings SET enabled_hanzi_facets = '["meaning","write"]' WHERE user_id = ?;
	`, userID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO cards (id, user_id, subject_type, hanzi_literal, vocab_id, facet, state, due_at, reps, stability, created_at, updated_at)
		VALUES
			('legacy-write', ?, 'hanzi', '水', '', 'write', 'review', ?, 3, 7, ?, ?),
			('existing-audio', ?, 'vocab', '', '22222222-2222-4222-8222-222222222222', 'audio', 'review', ?, 4, 8, ?, ?),
			('existing-meaning', ?, 'vocab', '', '22222222-2222-4222-8222-222222222222', 'meaning', 'review', ?, 5, 9, ?, ?)
	`, userID, now, now, now, userID, now, now, now, userID, now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ mode, id string }{
		{mode: "hanzi"},
		{mode: "all", id: "existing-meaning"},
		{mode: "audio", id: "existing-audio"},
	} {
		card, err := st.GetNextStudyCard(ctx, userID, want.mode, engine)
		if err != nil || (want.id == "" && card != nil) || (want.id != "" && (card == nil || card.Card.ID != want.id)) {
			t.Fatalf("modo %s: card=%+v, erro=%v", want.mode, card, err)
		}
		if want.mode == "audio" && (card.Card.Reps != 4 || card.Pending != 1) {
			t.Fatalf("estado da escuta: %+v", card)
		}
	}
	if _, err := st.SubmitCardReview(ctx, userID, "legacy-write", srs.RatingGood, 100); err != nil {
		t.Fatalf("revisão em trânsito da escrita: %v", err)
	}
	if _, err := st.SubmitCardReview(ctx, userID, "existing-meaning", srs.RatingGood, 100); err != nil {
		t.Fatal(err)
	}
	card, err := st.GetNextStudyCard(ctx, userID, "audio", engine)
	if err != nil || card == nil || card.Card.ID != "existing-audio" {
		t.Fatalf("a revisão de significado consumiu a fila de áudio: %+v, %v", card, err)
	}
	for _, filter := range []string{"all", "audio"} {
		items, err := st.ListUserCards(ctx, userID, "", filter, 10)
		if err != nil || len(items) != 1 || (items[0].Facet == domain.FacetAudio) != (filter == "audio") {
			t.Fatalf("coleção %s: %+v, %v", filter, items, err)
		}
	}
	count, _, err := st.UnlockHSKBatch(ctx, userID, 1, "hanzi", 3)
	if err != nil || count != 3 {
		t.Fatalf("destrave após aposentar escrita: %d, %v", count, err)
	}
	var writingCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM cards WHERE user_id = ? AND facet = 'write'`, userID).Scan(&writingCount); err != nil || writingCount != 1 {
		t.Fatalf("cards de escrita: %d, %v", writingCount, err)
	}
}
