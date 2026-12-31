package localdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/srs"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func (s *Store) GetUserSettings(ctx context.Context, userID string) (domain.UserSettings, error) {
	cfg := domain.DefaultUserSettings(userID)
	if userID == "" {
		return cfg, nil
	}
	var enforceGate, showTrad, showZhuyin int
	var weightsJSON, vFacetsJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT
			daily_new_hanzi_limit, daily_new_vocab_limit, daily_review_limit,
			enforce_hanzi_first_gate, hanzi_unlock_min_stability, desired_retention,
			fsrs_weights, enabled_vocab_facets,
			show_traditional, show_zhuyin
		FROM user_settings
		WHERE user_id = ?
	`, userID).Scan(
		&cfg.DailyNewHanziLimit, &cfg.DailyNewVocabLimit, &cfg.DailyReviewLimit,
		&enforceGate, &cfg.HanziUnlockMinStab, &cfg.DesiredRetention,
		&weightsJSON, &vFacetsJSON,
		&showTrad, &showZhuyin,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("falha ao carregar user_settings SQLite: %w", err)
	}
	cfg.EnforceHanziFirstGate = enforceGate != 0
	cfg.ShowTraditional = showTrad != 0
	cfg.ShowZhuyin = showZhuyin != 0
	weights := domain.ResolveFSRSWeights(unmarshalFloat64Slice(weightsJSON))
	cfg.FSRSWeights = weights[:]
	if vf := unmarshalStringSlice(vFacetsJSON); len(vf) > 0 {
		cfg.EnabledVocabFacets = nil
		for _, f := range vf {
			cfg.EnabledVocabFacets = append(cfg.EnabledVocabFacets, domain.CardFacet(f))
		}
	}
	return cfg, nil
}

// UpdateUserSettings persists FSRS preferences locally and queues a sync_outbox event atomically.
func (s *Store) UpdateUserSettings(ctx context.Context, userID string, cfg domain.UserSettings) error {
	cfg = domain.NormalizeUserSettings(cfg)
	hFacets := domain.FacetsToStrings(cfg.EnabledHanziFacets, []string{"meaning"})
	vFacets := domain.FacetsToStrings(cfg.EnabledVocabFacets, []string{"meaning", "audio"})
	nowStr := formatTimeUTC(time.Now().UTC())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO user_settings (
			user_id, daily_new_hanzi_limit, daily_new_vocab_limit, daily_review_limit,
			enforce_hanzi_first_gate, hanzi_unlock_min_stability, desired_retention,
			fsrs_weights, enabled_hanzi_facets, enabled_vocab_facets,
			show_traditional, show_zhuyin, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			daily_new_hanzi_limit      = excluded.daily_new_hanzi_limit,
			daily_new_vocab_limit      = excluded.daily_new_vocab_limit,
			daily_review_limit         = excluded.daily_review_limit,
			enforce_hanzi_first_gate   = excluded.enforce_hanzi_first_gate,
			hanzi_unlock_min_stability = excluded.hanzi_unlock_min_stability,
			desired_retention          = excluded.desired_retention,
			fsrs_weights               = excluded.fsrs_weights,
			enabled_hanzi_facets       = excluded.enabled_hanzi_facets,
			enabled_vocab_facets       = excluded.enabled_vocab_facets,
			show_traditional           = excluded.show_traditional,
			show_zhuyin                = excluded.show_zhuyin,
			updated_at                 = excluded.updated_at
	`, userID, cfg.DailyNewHanziLimit, cfg.DailyNewVocabLimit, cfg.DailyReviewLimit,
		boolToInt(cfg.EnforceHanziFirstGate), cfg.HanziUnlockMinStab, cfg.DesiredRetention,
		marshalJSONString(cfg.FSRSWeights), marshalJSONString(hFacets), marshalJSONString(vFacets),
		boolToInt(cfg.ShowTraditional), boolToInt(cfg.ShowZhuyin), nowStr)
	if err != nil {
		return fmt.Errorf("falha ao atualizar user_settings SQLite: %w", err)
	}

	if err := enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "user_settings",
		EntityID:   userID,
		Op:         "upsert",
		Payload: map[string]any{
			"user_id":                    userID,
			"daily_new_hanzi_limit":      cfg.DailyNewHanziLimit,
			"daily_new_vocab_limit":      cfg.DailyNewVocabLimit,
			"daily_review_limit":         cfg.DailyReviewLimit,
			"enforce_hanzi_first_gate":   cfg.EnforceHanziFirstGate,
			"hanzi_unlock_min_stability": cfg.HanziUnlockMinStab,
			"desired_retention":          cfg.DesiredRetention,
			"fsrs_weights":               cfg.FSRSWeights,
			"enabled_hanzi_facets":       hFacets,
			"enabled_vocab_facets":       vFacets,
			"show_traditional":           cfg.ShowTraditional,
			"show_zhuyin":                cfg.ShowZhuyin,
			"updated_at":                 nowStr,
		},
	}); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) GetDashboardStats(ctx context.Context, userID string) (supabase.DashboardStats, error) {
	var stats supabase.DashboardStats
	cfg, err := s.GetUserSettings(ctx, userID)
	if err != nil {
		return stats, err
	}
	stats.Settings = cfg

	nowUTC := time.Now().UTC()
	nowStr := formatTimeUTC(nowUTC)
	dayStart := formatTimeUTC(time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 0, 0, 0, 0, time.UTC))

	rows, err := s.db.QueryContext(ctx, `
		SELECT
			c.id, c.subject_type, c.state, c.due_at, c.reps, c.stability, c.lapses,
			COALESCE(c.hanzi_literal, ''), COALESCE(v.simplified, ''), COALESCE(v.pinyin, ''), COALESCE(h.pinyin_readings, '[]')
		FROM cards c
		LEFT JOIN vocab_items v ON v.id = c.vocab_id
		LEFT JOIN hanzi h ON h.literal = c.hanzi_literal
		WHERE c.user_id = ? AND c.is_suspended = 0 AND c.is_buried = 0
		  AND c.facet NOT IN ('write', 'audio')
	`, userID)
	if err != nil {
		return stats, err
	}
	var cardInputs []supabase.AnalyticsCardInput
	for rows.Next() {
		var cardID, subj, st, dueStr, hLit, vSimp, vPin, hPinJSON string
		var reps, lapses int
		var stab float64
		if err := rows.Scan(&cardID, &subj, &st, &dueStr, &reps, &stab, &lapses, &hLit, &vSimp, &vPin, &hPinJSON); err != nil {
			rows.Close()
			return stats, err
		}
		display := vSimp
		pinyin := vPin
		if subj == "hanzi" {
			display = hLit
			if py := unmarshalStringSlice(hPinJSON); len(py) > 0 {
				pinyin = py[0]
			} else {
				pinyin = ""
			}
		}
		cardInputs = append(cardInputs, supabase.AnalyticsCardInput{
			CardID:      cardID,
			SubjectType: subj,
			State:       st,
			Display:     display,
			Pinyin:      pinyin,
			DueAt:       parseTimeUTC(dueStr),
			Stability:   stab,
			Lapses:      lapses,
		})
		if subj == "hanzi" {
			stats.TotalHanziCards++
			if reps > 0 && stab >= cfg.HanziUnlockMinStab {
				stats.HanziReadyTotal++
			}
			switch st {
			case "new":
				stats.HanziNew++
			case "learning", "relearning":
				stats.HanziLearning++
			case "review":
				if dueStr <= nowStr {
					stats.HanziDue++
				}
			}
		} else {
			stats.TotalVocabCards++
			switch st {
			case "learning", "relearning":
				stats.VocabLearning++
			case "review":
				if dueStr <= nowStr {
					stats.VocabDue++
				}
			}
		}
	}
	rows.Close()

	if err := s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE
				WHEN NOT ? OR NOT EXISTS (
					SELECT 1 FROM vocab_hanzi_map vhm
					WHERE vhm.vocab_id = c.vocab_id
					  AND NOT EXISTS (
						SELECT 1 FROM cards hc
						WHERE hc.user_id = ? AND hc.subject_type = 'hanzi'
						  AND hc.hanzi_literal = vhm.hanzi_char
						  AND hc.reps > 0 AND hc.stability >= ?
					  )
				) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE
				WHEN ? AND EXISTS (
					SELECT 1 FROM vocab_hanzi_map vhm
					WHERE vhm.vocab_id = c.vocab_id
					  AND NOT EXISTS (
						SELECT 1 FROM cards hc
						WHERE hc.user_id = ? AND hc.subject_type = 'hanzi'
						  AND hc.hanzi_literal = vhm.hanzi_char
						  AND hc.reps > 0 AND hc.stability >= ?
					  )
				) THEN 1 ELSE 0 END), 0)
		FROM cards c
		WHERE c.user_id = ? AND c.subject_type = 'vocab' AND c.state = 'new'
		  AND c.is_suspended = 0 AND c.is_buried = 0
		  AND c.facet NOT IN ('write', 'audio')
	`, boolToInt(cfg.EnforceHanziFirstGate), userID, cfg.HanziUnlockMinStab,
		boolToInt(cfg.EnforceHanziFirstGate), userID, cfg.HanziUnlockMinStab,
		userID).Scan(&stats.VocabNewEligible, &stats.VocabNewGated); err != nil {
		return stats, err
	}

	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM review_logs rl LEFT JOIN cards c ON c.id = rl.card_id
		WHERE rl.user_id = ? AND rl.reviewed_at >= ? AND COALESCE(c.facet, 'meaning') <> 'write'
	`, userID, dayStart).Scan(&stats.ReviewedToday); err != nil {
		return stats, err
	}

	stats.StreakDays, err = s.computeStreakDays(ctx, userID)
	if err != nil {
		return stats, err
	}

	levels := make([]supabase.HSKLevelProgress, 7)
	for lvl := int16(1); lvl <= 7; lvl++ {
		lbl := fmt.Sprintf("HSK %d", lvl)
		if lvl == 7 {
			lbl = "HSK 7-9"
		}
		levels[lvl-1] = supabase.HSKLevelProgress{Level: lvl, Label: lbl}
	}

	hRows, err := s.db.QueryContext(ctx, `
		SELECT
			h.hsk_level_min,
			COUNT(*),
			COALESCE(SUM(CASE WHEN EXISTS (
				SELECT 1 FROM cards c WHERE c.user_id = ? AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
			) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN EXISTS (
				SELECT 1 FROM cards c WHERE c.user_id = ? AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
				  AND c.reps > 0 AND c.stability >= ?
			) THEN 1 ELSE 0 END), 0)
		FROM hanzi h
		WHERE h.hsk_level_min BETWEEN 1 AND 7
		GROUP BY h.hsk_level_min
	`, userID, userID, cfg.HanziUnlockMinStab)
	if err != nil {
		return stats, err
	}
	for hRows.Next() {
		var lvl int16
		var total, unlocked, ready int
		if err := hRows.Scan(&lvl, &total, &unlocked, &ready); err != nil {
			hRows.Close()
			return stats, err
		}
		if lvl >= 1 && lvl <= 7 {
			levels[lvl-1].TotalHanzi = total
			levels[lvl-1].UnlockedHanzi = unlocked
			levels[lvl-1].ReadyHanzi = ready
		}
	}
	hRows.Close()

	vRows, err := s.db.QueryContext(ctx, `
		SELECT
			s.hsk_level,
			COUNT(DISTINCT s.vocab_id),
			COUNT(DISTINCT c.vocab_id)
		FROM hsk_syllabus_entries s
		LEFT JOIN cards c
		  ON c.user_id = ? AND c.subject_type = 'vocab' AND c.vocab_id = s.vocab_id
		GROUP BY s.hsk_level
	`, userID)
	if err != nil {
		return stats, err
	}
	for vRows.Next() {
		var lvl int16
		var total, unlocked int
		if err := vRows.Scan(&lvl, &total, &unlocked); err != nil {
			vRows.Close()
			return stats, err
		}
		if lvl >= 1 && lvl <= 7 {
			levels[lvl-1].TotalVocab = total
			levels[lvl-1].UnlockedVocab = unlocked
		}
	}
	vRows.Close()

	stats.HSK = levels

	sinceWindow := formatTimeUTC(nowUTC.AddDate(0, 0, -120))
	lRows, err := s.db.QueryContext(ctx, `
		SELECT rl.reviewed_at, rl.rating, rl.state_before, COALESCE(c.subject_type, ''), rl.review_duration_ms
		FROM review_logs rl
		LEFT JOIN cards c ON c.id = rl.card_id
		WHERE rl.user_id = ? AND rl.reviewed_at >= ? AND COALESCE(c.facet, 'meaning') <> 'write'
	`, userID, sinceWindow)
	if err != nil {
		return stats, err
	}
	var logInputs []supabase.AnalyticsLogInput
	for lRows.Next() {
		var revStr, stateBefore, subj string
		var rating, durMs int
		if err := lRows.Scan(&revStr, &rating, &stateBefore, &subj, &durMs); err != nil {
			lRows.Close()
			return stats, err
		}
		logInputs = append(logInputs, supabase.AnalyticsLogInput{
			ReviewedAt:  parseTimeUTC(revStr),
			Rating:      rating,
			StateBefore: stateBefore,
			SubjectType: subj,
			DurationMs:  durMs,
		})
	}
	lRows.Close()
	if err := lRows.Err(); err != nil {
		return stats, err
	}

	stats.FSRS = supabase.ComputeFSRSAnalytics(time.Now().Local(), cardInputs, logInputs)
	return stats, nil
}

func (s *Store) computeStreakDays(ctx context.Context, userID string) (int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT substr(reviewed_at, 1, 10) AS d
		FROM review_logs
		WHERE user_id = ?
		ORDER BY d DESC
		LIMIT 60
	`, userID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var days []time.Time
	for rows.Next() {
		var dStr string
		if err := rows.Scan(&dStr); err != nil {
			return 0, err
		}
		day, err := time.Parse("2006-01-02", dStr)
		if err != nil {
			continue
		}
		days = append(days, day)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return domain.ComputeStreakDays(days, time.Now().UTC()), nil
}

// GetNextStudyCard selects and hydrates the next study card following Hanzi-First priorities.
func (s *Store) GetNextStudyCard(ctx context.Context, userID, mode string, engine *dictionary.Engine, skip ...string) (*supabase.StudyCard, error) {
	cfg, err := s.GetUserSettings(ctx, userID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	nowStr := formatTimeUTC(now)
	aheadStr := formatTimeUTC(now.Add(15 * time.Minute))
	dayStart := now.Format(time.DateOnly)
	dayEnd := now.AddDate(0, 0, 1).Format(time.DateOnly)
	audio := mode == "audio"
	previous := ""
	if len(skip) > 0 {
		previous = skip[0]
	}

	var newHanziToday, newVocabToday, reviewsToday int
	if err := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE state_before = 'new' AND subject_type = 'hanzi'),
			COUNT(*) FILTER (WHERE state_before = 'new' AND subject_type = 'vocab'),
			COUNT(*)
		FROM (
			SELECT rl.state_before, c.subject_type
			FROM review_logs rl JOIN cards c ON c.id = rl.card_id
			WHERE rl.user_id = ? AND rl.reviewed_at >= ? AND rl.reviewed_at < ?
			  AND c.facet <> 'write' AND (c.facet = 'audio') = ?
			UNION ALL
			SELECT state, subject_type FROM cards
			WHERE id = ? AND user_id = ? AND facet <> 'write' AND (facet = 'audio') = ?
		)
	`, userID, dayStart, dayEnd, boolToInt(audio), previous, userID, boolToInt(audio)).Scan(&newHanziToday, &newVocabToday, &reviewsToday); err != nil {
		return nil, err
	}

	allowNewHanzi := (mode == "all" || mode == "hanzi") && newHanziToday < int(cfg.DailyNewHanziLimit)
	allowNewVocab := (mode == "all" || mode == "vocab" || audio) && newVocabToday < int(cfg.DailyNewVocabLimit)
	allowReview := reviewsToday < int(cfg.DailyReviewLimit)

	var subjFilter string
	switch mode {
	case "hanzi":
		subjFilter = "AND c.subject_type = 'hanzi'"
	case "vocab", "audio":
		subjFilter = "AND c.subject_type = 'vocab'"
	}

	query := fmt.Sprintf(`
		SELECT
			c.id, c.user_id, c.subject_type, c.hanzi_literal, c.vocab_id, c.sentence_id,
			c.facet, c.state, c.due_at, c.stability, c.difficulty,
			c.elapsed_days, c.scheduled_days, c.reps, c.lapses, c.learning_step,
			c.last_review_at, c.is_suspended, c.is_buried, c.created_at, c.updated_at,
			COUNT(*) OVER (),
			COUNT(*) FILTER (WHERE c.state = 'new') OVER (),
			COUNT(*) FILTER (WHERE c.state = 'review') OVER ()
		FROM cards c
		LEFT JOIN hanzi h ON c.subject_type = 'hanzi' AND h.literal = c.hanzi_literal
		LEFT JOIN vocab_items v ON c.subject_type = 'vocab' AND v.id = c.vocab_id
		WHERE c.user_id = ? AND c.is_suspended = 0 AND c.is_buried = 0
		  AND c.id <> ?
		  AND c.facet <> 'write' AND (c.facet = 'audio') = ?
		  %s
		  AND (
			(c.state IN ('learning', 'relearning') AND c.due_at <= ?)
			OR (? AND c.state = 'review' AND c.due_at <= ?)
			OR (? AND c.subject_type = 'hanzi' AND c.state = 'new')
			OR (? AND c.subject_type = 'vocab' AND c.state = 'new' AND (
				NOT ? OR NOT EXISTS (
					SELECT 1 FROM vocab_hanzi_map vhm
					WHERE vhm.vocab_id = c.vocab_id
					  AND NOT EXISTS (
						SELECT 1 FROM cards hc
						WHERE hc.user_id = ? AND hc.subject_type = 'hanzi'
						  AND hc.hanzi_literal = vhm.hanzi_char
						  AND hc.reps > 0 AND hc.stability >= ?
					  )
				)
			))
		  )
		ORDER BY
			CASE
				WHEN c.state IN ('learning', 'relearning') AND c.due_at <= ? THEN 1
				WHEN c.state = 'review' AND c.due_at <= ? THEN 2
				WHEN c.state = 'new' AND c.subject_type = 'hanzi' THEN 3
				WHEN c.state = 'new' AND c.subject_type = 'vocab' THEN 4
				ELSE 5
			END ASC,
			CASE WHEN c.subject_type = 'hanzi' THEN 0 ELSE 1 END ASC,
			CASE WHEN c.facet = 'audio' THEN random() END,
			CASE WHEN c.state = 'new' AND c.learning_step > 0 THEN 0 ELSE COALESCE(NULLIF(h.hsk_level_min, 0), NULLIF(v.hsk_level_min, 0), 99) END ASC,
			c.due_at ASC,
			c.created_at ASC
		LIMIT 1
	`, subjFilter)

	row := s.db.QueryRowContext(ctx, query,
		userID, previous, boolToInt(audio), aheadStr,
		boolToInt(allowReview), nowStr,
		boolToInt(allowNewHanzi),
		boolToInt(allowNewVocab), boolToInt(cfg.EnforceHanziFirstGate), userID, cfg.HanziUnlockMinStab,
		nowStr, nowStr,
	)
	var pending, pendingNew, pendingReview int
	card, err := scanLocalCardRow(row, &pending, &pendingNew, &pendingReview)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	study, err := s.hydrateStudyCard(ctx, userID, card, cfg, engine)
	if err != nil {
		return nil, err
	}
	if audio {
		study.Pending = domain.CapAudioPending(cfg, pending, pendingNew, pendingReview, newVocabToday, reviewsToday)
	}
	return study, nil
}

func (s *Store) hydrateStudyCard(ctx context.Context, userID string, card domain.Card, cfg domain.UserSettings, engine *dictionary.Engine) (*supabase.StudyCard, error) {
	sc := &supabase.StudyCard{
		Card:     card,
		Previews: srs.NewScheduler(cfg.FSRSWeights, cfg.DesiredRetention).PreviewRatings(card, time.Now().UTC()),
	}
	knownSnap, err := s.LoadUserKnownSnapshot(ctx, userID)
	if err != nil {
		log.Printf("[localdb] hydrate known snapshot warning: %v", err)
	}

	if card.SubjectType == domain.CardSubjectHanzi {
		hd, err := s.GetHanziDetail(ctx, userID, card.HanziLiteral)
		if err != nil {
			return nil, err
		}
		sc.Hanzi = &hd
		var cerr error
		sc.Confusables, cerr = s.GetConfusablesForHanzi(ctx, userID, card.HanziLiteral)
		if cerr != nil {
			log.Printf("[localdb] hydrate confusables %s warning: %v", card.HanziLiteral, cerr)
		}
		var eerr error
		sc.Examples, eerr = s.FindIPlusOneSentences(ctx, card.HanziLiteral, knownSnap, 2)
		if eerr != nil {
			log.Printf("[localdb] hydrate examples %s warning: %v", card.HanziLiteral, eerr)
		}
	} else {
		vp, err := s.loadStudyVocabPayload(ctx, userID, card.VocabID, engine)
		if err != nil {
			return nil, err
		}
		sc.Vocab = vp
		var eerr error
		sc.Examples, eerr = s.FindIPlusOneSentences(ctx, vp.Simplified, knownSnap, 2)
		if eerr != nil {
			log.Printf("[localdb] hydrate examples %s warning: %v", vp.Simplified, eerr)
		}
	}

	if card.SentenceID != "" {
		if sent, err := s.loadSentenceByID(ctx, card.SentenceID); err == nil {
			sc.Sentence = &sent
		}
	}
	return sc, nil
}

func (s *Store) loadStudyVocabPayload(ctx context.Context, userID, vocabID string, engine *dictionary.Engine) (*supabase.StudyVocabPayload, error) {
	var vp supabase.StudyVocabPayload
	var posJSON, enJSON, ptJSON, audioKey string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, simplified, traditional, pinyin, pinyin_numbered, zhuyin,
		       pos_tags, meanings_en, meanings_pt, hsk_level_min, audio_storage_key
		FROM vocab_items
		WHERE id = ?
	`, vocabID).Scan(
		&vp.VocabID, &vp.Simplified, &vp.Traditional, &vp.Pinyin, &vp.PinyinNumbered, &vp.Zhuyin,
		&posJSON, &enJSON, &ptJSON, &vp.HSKLevelMin, &audioKey,
	)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar vocab %s SQLite: %w", vocabID, err)
	}
	vp.Syllables = dictionary.SplitSyllablesWithTones(vp.Pinyin, vp.PinyinNumbered)
	vp.PoS = dictionary.DescribePoS(unmarshalStringSlice(posJSON))
	vp.MeaningsEN = unmarshalStringSlice(enJSON)
	vp.MeaningsPT = unmarshalStringSlice(ptJSON)
	vp.AudioURL = dictionary.AudioURLFromKey(audioKey)
	if engine != nil {
		snap, _ := s.LoadUserKnownSnapshot(ctx, userID)
		_, hl, _, _ := engine.LookupWord(vp.Simplified, snap)
		vp.HanziBreakdown = hl
	}
	return &vp, nil
}

func (s *Store) loadSentenceByID(ctx context.Context, sentenceID string) (domain.Sentence, error) {
	var sent domain.Sentence
	var srcType, createdStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, target_hanzi, target_vocab_id, chinese_text,
		       target_word_text, target_pos, pinyin_text, translation_text,
		       source_type, source_title, source_url, created_at
		FROM sentences WHERE id = ?
	`, sentenceID).Scan(
		&sent.ID, &sent.UserID, &sent.TargetHanzi, &sent.TargetVocabID,
		&sent.ChineseText, &sent.TargetWordText, &sent.TargetPoS,
		&sent.PinyinText, &sent.TranslationText, &srcType,
		&sent.SourceTitle, &sent.SourceURL, &createdStr,
	)
	sent.SourceType = domain.MiningSourceType(srcType)
	sent.CreatedAt = parseTimeUTC(createdStr)
	return sent, err
}

// SubmitCardReview executes a local FSRS review and queues card + review_log outbox entries atomically.
func (s *Store) SubmitCardReview(ctx context.Context, userID, cardID string, rating srs.Rating, durationMs int32, attempts ...domain.ReviewAttempt) (domain.Card, error) {
	cfg, err := s.GetUserSettings(ctx, userID)
	if err != nil {
		return domain.Card{}, err
	}
	sched := srs.NewScheduler(cfg.FSRSWeights, cfg.DesiredRetention)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Card{}, err
	}
	defer func() { _ = tx.Rollback() }()

	card, err := scanLocalCardRow(tx.QueryRowContext(ctx, `
		SELECT
			id, user_id, subject_type, hanzi_literal, vocab_id, sentence_id,
			facet, state, due_at, stability, difficulty,
			elapsed_days, scheduled_days, reps, lapses, learning_step,
			last_review_at, is_suspended, is_buried, created_at, updated_at
		FROM cards
		WHERE id = ? AND user_id = ?
	`, cardID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Card{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Card{}, err
	}

	reviewID := newUUID()
	if len(attempts) > 0 {
		attempt := attempts[0]
		var alreadySaved bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM review_logs WHERE id = ? AND card_id = ? AND user_id = ?)
		`, attempt.ID, cardID, userID).Scan(&alreadySaved); err != nil {
			return domain.Card{}, fmt.Errorf("falha ao verificar revisão confirmada: %w", err)
		}
		if alreadySaved {
			return card, nil
		}
		if !card.UpdatedAt.Equal(attempt.Version) || card.IsSuspended || card.IsBuried {
			return domain.Card{}, domain.ErrReviewConflict
		}
		reviewID = attempt.ID
	}
	res, err := sched.Review(card, rating, time.Now().UTC(), durationMs)
	if err != nil {
		return domain.Card{}, err
	}
	res.ReviewLog.ID = reviewID

	if err := persistReviewInTx(ctx, tx, res.Card, res.ReviewLog); err != nil {
		return domain.Card{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Card{}, err
	}
	return res.Card, nil
}

func persistReviewInTx(ctx context.Context, tx *sql.Tx, card domain.Card, rl domain.ReviewLog) error {
	dueStr := formatTimeUTC(card.DueAt)
	lastRevStr := formatTimePtrUTC(card.LastReviewAt)
	updStr := formatTimeUTC(card.UpdatedAt)
	if _, err := tx.ExecContext(ctx, `
		UPDATE cards
		SET state = ?, due_at = ?, stability = ?, difficulty = ?,
		    elapsed_days = ?, scheduled_days = ?, reps = ?, lapses = ?,
		    learning_step = ?, last_review_at = ?, updated_at = ?
		WHERE id = ?
	`, string(card.State), dueStr, card.Stability, card.Difficulty,
		card.ElapsedDays, card.ScheduledDays, card.Reps, card.Lapses,
		card.LearningStep, lastRevStr, updStr, card.ID); err != nil {
		return err
	}

	revAtStr := formatTimeUTC(rl.ReviewedAt)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO review_logs (
			id, card_id, user_id, rating, state_before,
			stability_before, difficulty_before, elapsed_days,
			scheduled_days, review_duration_ms, reviewed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rl.ID, rl.CardID, rl.UserID, rl.Rating, string(rl.StateBefore),
		rl.StabilityBefore, rl.DifficultyBefore, rl.ElapsedDays,
		rl.ScheduledDays, rl.ReviewDurationMs, revAtStr); err != nil {
		return err
	}

	if err := enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "card",
		EntityID:   card.ID,
		Op:         "upsert",
		Payload:    cardToSyncMap(card),
	}); err != nil {
		return err
	}
	return enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "review_log",
		EntityID:   rl.ID,
		Op:         "insert",
		Payload: map[string]any{
			"id":                 rl.ID,
			"card_id":            rl.CardID,
			"user_id":            rl.UserID,
			"rating":             rl.Rating,
			"state_before":       string(rl.StateBefore),
			"stability_before":   rl.StabilityBefore,
			"difficulty_before":  rl.DifficultyBefore,
			"elapsed_days":       rl.ElapsedDays,
			"scheduled_days":     rl.ScheduledDays,
			"review_duration_ms": rl.ReviewDurationMs,
			"reviewed_at":        revAtStr,
		},
	})
}

func (s *Store) ListUserCards(ctx context.Context, userID, search, filter string, limit int) ([]supabase.CollectionItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	cfg, err := s.GetUserSettings(ctx, userID)
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(search))
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			c.id, c.subject_type, c.facet,
			CASE WHEN c.subject_type = 'hanzi' THEN c.hanzi_literal ELSE COALESCE(v.simplified, '') END,
			CASE WHEN c.subject_type = 'hanzi' THEN COALESCE(h.traditional, '') ELSE COALESCE(v.traditional, '') END,
			CASE WHEN c.subject_type = 'hanzi' THEN COALESCE(h.pinyin_readings, '[]') ELSE COALESCE(v.pinyin, '') END,
			CASE WHEN c.subject_type = 'hanzi' THEN COALESCE(h.meanings_en, '[]') ELSE COALESCE(v.meanings_en, '[]') END,
			CASE WHEN c.subject_type = 'hanzi' THEN COALESCE(h.pos_tags, '[]') ELSE COALESCE(v.pos_tags, '[]') END,
			c.state, c.stability, c.reps, c.lapses, c.due_at,
			c.vocab_id
		FROM cards c
		LEFT JOIN hanzi h ON c.subject_type = 'hanzi' AND h.literal = c.hanzi_literal
		LEFT JOIN vocab_items v ON c.subject_type = 'vocab' AND v.id = c.vocab_id
		WHERE c.user_id = ?
		  AND c.facet <> 'write' AND (c.facet = 'audio') = ?
		  AND (
			? = 'all' OR ? = ''
			OR (? = 'hanzi' AND c.subject_type = 'hanzi')
			OR (? IN ('vocab', 'audio') AND c.subject_type = 'vocab')
			OR (? = 'gated' AND c.subject_type = 'vocab' AND ?)
		  )
		ORDER BY c.created_at DESC
		LIMIT 300
	`, userID, boolToInt(filter == "audio"), filter, filter, filter, filter, filter, boolToInt(cfg.EnforceHanziFirstGate))
	if err != nil {
		return nil, err
	}
	type rawCardRow struct {
		item    supabase.CollectionItem
		vocabID string
	}
	var raw []rawCardRow
	for rows.Next() {
		var it supabase.CollectionItem
		var subj, facet, pyRaw, enRaw, posRaw, state, dueStr, vocabID string
		if err := rows.Scan(
			&it.CardID, &subj, &facet,
			&it.DisplayText, &it.Traditional, &pyRaw, &enRaw, &posRaw,
			&state, &it.Stability, &it.Reps, &it.Lapses, &dueStr, &vocabID,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		it.SubjectType = domain.CardSubjectType(subj)
		it.Facet = domain.CardFacet(facet)
		it.State = domain.FSRSState(state)
		it.DueAt = parseTimeUTC(dueStr)
		it.PoSTags = unmarshalStringSlice(posRaw)

		if it.SubjectType == domain.CardSubjectHanzi {
			pys := unmarshalStringSlice(pyRaw)
			if len(pys) > 0 {
				it.Pinyin = pys[0]
			}
		} else {
			it.Pinyin = pyRaw
		}
		ens := unmarshalStringSlice(enRaw)
		if len(ens) > 0 {
			it.MeaningPreview = ens[0]
		}
		raw = append(raw, rawCardRow{item: it, vocabID: vocabID})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	var items []supabase.CollectionItem
	for _, r := range raw {
		it := r.item
		if it.SubjectType == domain.CardSubjectVocab && cfg.EnforceHanziFirstGate && r.vocabID != "" {
			var merr error
			it.MissingHanzi, merr = s.missingHanziForVocab(ctx, userID, r.vocabID, cfg.HanziUnlockMinStab)
			if merr != nil {
				log.Printf("[localdb] missingHanziForVocab %s warning: %v", r.vocabID, merr)
			}
			it.GateBlocked = len(it.MissingHanzi) > 0
		}
		if filter == "gated" && !it.GateBlocked {
			continue
		}
		if q != "" {
			hay := strings.ToLower(it.DisplayText + " " + it.Traditional + " " + it.Pinyin + " " + it.MeaningPreview)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		items = append(items, it)
		if len(items) >= limit {
			break
		}
	}
	return items, nil
}

func (s *Store) missingHanziForVocab(ctx context.Context, userID, vocabID string, minStab float64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT vhm.hanzi_char
		FROM vocab_hanzi_map vhm
		WHERE vhm.vocab_id = ?
		  AND NOT EXISTS (
			SELECT 1 FROM cards hc
			WHERE hc.user_id = ? AND hc.subject_type = 'hanzi'
			  AND hc.hanzi_literal = vhm.hanzi_char
			  AND hc.reps > 0 AND hc.stability >= ?
		  )
	`, vocabID, userID, minStab)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ch string
		if err := rows.Scan(&ch); err == nil {
			out = append(out, ch)
		}
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanLocalCardRow(row rowScanner, extra ...any) (domain.Card, error) {
	var c domain.Card
	var subj, facet, state, dueStr, lastRevStr, createdStr, updatedStr string
	var susp, buried int
	dest := []any{
		&c.ID, &c.UserID, &subj, &c.HanziLiteral, &c.VocabID, &c.SentenceID,
		&facet, &state, &dueStr, &c.Stability, &c.Difficulty,
		&c.ElapsedDays, &c.ScheduledDays, &c.Reps, &c.Lapses, &c.LearningStep,
		&lastRevStr, &susp, &buried, &createdStr, &updatedStr,
	}
	err := row.Scan(append(dest, extra...)...)
	if err != nil {
		return c, err
	}
	c.SubjectType = domain.CardSubjectType(subj)
	c.Facet = domain.CardFacet(facet)
	c.State = domain.FSRSState(state)
	c.DueAt = parseTimeUTC(dueStr)
	if lastRevStr != "" {
		t := parseTimeUTC(lastRevStr)
		c.LastReviewAt = &t
	}
	c.IsSuspended = susp != 0
	c.IsBuried = buried != 0
	c.CreatedAt = parseTimeUTC(createdStr)
	c.UpdatedAt = parseTimeUTC(updatedStr)
	return c, nil
}
