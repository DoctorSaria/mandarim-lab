package supabase

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/srs"
)

// HSKLevelProgress summarizes Hanzi and Vocab progress for a single HSK level (1..7).
type HSKLevelProgress struct {
	Level         int16
	Label         string
	TotalHanzi    int
	UnlockedHanzi int
	ReadyHanzi    int
	TotalVocab    int
	UnlockedVocab int
}

// DashboardStats aggregates study queue counts, daily review metrics, and HSK progress.
type DashboardStats struct {
	HanziNew         int
	HanziLearning    int
	HanziDue         int
	VocabNewEligible int
	VocabNewGated    int
	VocabLearning    int
	VocabDue         int
	ReviewedToday    int
	StreakDays       int
	TotalHanziCards  int
	TotalVocabCards  int
	HanziReadyTotal  int
	Settings         domain.UserSettings
	HSK              []HSKLevelProgress
	FSRS             FSRSAnalytics
}

// StudyVocabPayload carries rich Mandarin fields for reviewing a vocabulary card.
type StudyVocabPayload struct {
	VocabID        string
	Simplified     string
	Traditional    string
	Pinyin         string
	PinyinNumbered string
	Syllables      []dictionary.SyllableTone
	Zhuyin         string
	PoS            []dictionary.PoSTag
	MeaningsEN     []string
	MeaningsPT     []string
	HSKLevelMin    int16
	AudioURL       string
	HanziBreakdown []dictionary.HanziLayer
}

// StudyCard is a hydrated polymorphic card ready for Web SRS review.
type StudyCard struct {
	Card        domain.Card
	Hanzi       *HanziDetail
	Vocab       *StudyVocabPayload
	Sentence    *domain.Sentence
	Confusables []dictionary.ConfusableHint
	Examples    []ExampleSentence
	Previews    [4]srs.RatingPreview
	Pending     int
}

// CollectionItem represents one card row in the Collection Explorer.
type CollectionItem struct {
	CardID         string
	SubjectType    domain.CardSubjectType
	Facet          domain.CardFacet
	DisplayText    string
	Traditional    string
	Pinyin         string
	MeaningPreview string
	PoSTags        []string
	State          domain.FSRSState
	Stability      float64
	Reps           int32
	Lapses         int32
	DueAt          time.Time
	GateBlocked    bool
	MissingHanzi   []string
}

// GetUserSettings reads per-user FSRS and Hanzi-First configuration.
func GetUserSettings(ctx context.Context, pool *pgxpool.Pool, userID string) (domain.UserSettings, error) {
	var s domain.UserSettings
	s.UserID = userID
	var vFacets []string
	err := pool.QueryRow(ctx, `
		SELECT
			daily_new_hanzi_limit,
			daily_new_vocab_limit,
			daily_review_limit,
			enforce_hanzi_first_gate,
			hanzi_unlock_min_stability,
			desired_retention::float8,
			fsrs_weights,
			enabled_vocab_facets::text[],
			show_traditional,
			show_zhuyin
		FROM public.user_settings
		WHERE user_id = $1::uuid
	`, userID).Scan(
		&s.DailyNewHanziLimit,
		&s.DailyNewVocabLimit,
		&s.DailyReviewLimit,
		&s.EnforceHanziFirstGate,
		&s.HanziUnlockMinStab,
		&s.DesiredRetention,
		&s.FSRSWeights,
		&vFacets,
		&s.ShowTraditional,
		&s.ShowZhuyin,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.DefaultUserSettings(userID), nil
		}
		return s, fmt.Errorf("falha ao carregar user_settings: %w", err)
	}
	for _, f := range vFacets {
		s.EnabledVocabFacets = append(s.EnabledVocabFacets, domain.CardFacet(f))
	}
	return domain.NormalizeUserSettings(s), nil
}

// UpdateUserSettings persists user FSRS and display preferences.
func UpdateUserSettings(ctx context.Context, pool *pgxpool.Pool, userID string, s domain.UserSettings) error {
	s = domain.NormalizeUserSettings(s)
	hFacets := domain.FacetsToStrings(s.EnabledHanziFacets, []string{"meaning"})
	vFacets := domain.FacetsToStrings(s.EnabledVocabFacets, []string{"meaning", "audio"})

	_, err := pool.Exec(ctx, `
		INSERT INTO public.user_settings (
			user_id, daily_new_hanzi_limit, daily_new_vocab_limit, daily_review_limit,
			enforce_hanzi_first_gate, hanzi_unlock_min_stability, desired_retention,
			enabled_hanzi_facets, enabled_vocab_facets, show_traditional, show_zhuyin, updated_at
		)
		VALUES (
			$1::uuid, $2, $3, $4,
			$5, $6, $7::numeric,
			$8::card_facet[], $9::card_facet[], $10, $11, now()
		)
		ON CONFLICT (user_id) DO UPDATE SET
			daily_new_hanzi_limit      = EXCLUDED.daily_new_hanzi_limit,
			daily_new_vocab_limit      = EXCLUDED.daily_new_vocab_limit,
			daily_review_limit         = EXCLUDED.daily_review_limit,
			enforce_hanzi_first_gate   = EXCLUDED.enforce_hanzi_first_gate,
			hanzi_unlock_min_stability = EXCLUDED.hanzi_unlock_min_stability,
			desired_retention          = EXCLUDED.desired_retention,
			enabled_hanzi_facets       = EXCLUDED.enabled_hanzi_facets,
			enabled_vocab_facets       = EXCLUDED.enabled_vocab_facets,
			show_traditional           = EXCLUDED.show_traditional,
			show_zhuyin                = EXCLUDED.show_zhuyin,
			updated_at                 = now()
	`, userID, s.DailyNewHanziLimit, s.DailyNewVocabLimit, s.DailyReviewLimit,
		s.EnforceHanziFirstGate, s.HanziUnlockMinStab, fmt.Sprintf("%.3f", s.DesiredRetention),
		hFacets, vFacets, s.ShowTraditional, s.ShowZhuyin)
	if err != nil {
		return fmt.Errorf("falha ao atualizar user_settings: %w", err)
	}
	return nil
}

// GetDashboardStats computes queue sizes, today's activity, and New HSK 1..7-9 progress.
func GetDashboardStats(ctx context.Context, pool *pgxpool.Pool, userID string) (DashboardStats, error) {
	var stats DashboardStats
	settings, err := GetUserSettings(ctx, pool, userID)
	if err != nil {
		return stats, err
	}
	stats.Settings = settings

	err = pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE subject_type = 'hanzi' AND state = 'new'),
			COUNT(*) FILTER (WHERE subject_type = 'hanzi' AND state IN ('learning', 'relearning')),
			COUNT(*) FILTER (WHERE subject_type = 'hanzi' AND state = 'review' AND due_at <= now()),
			COUNT(*) FILTER (WHERE subject_type = 'hanzi'),
			COUNT(*) FILTER (WHERE subject_type = 'hanzi' AND reps > 0 AND stability >= $2),
			COUNT(*) FILTER (WHERE subject_type = 'vocab' AND state IN ('learning', 'relearning')),
			COUNT(*) FILTER (WHERE subject_type = 'vocab' AND state = 'review' AND due_at <= now()),
			COUNT(*) FILTER (WHERE subject_type = 'vocab')
		FROM public.cards
		WHERE user_id = $1::uuid AND is_suspended = false AND is_buried = false
		  AND facet NOT IN ('write', 'audio')
	`, userID, settings.HanziUnlockMinStab).Scan(
		&stats.HanziNew,
		&stats.HanziLearning,
		&stats.HanziDue,
		&stats.TotalHanziCards,
		&stats.HanziReadyTotal,
		&stats.VocabLearning,
		&stats.VocabDue,
		&stats.TotalVocabCards,
	)
	if err != nil {
		return stats, fmt.Errorf("falha ao contar fila de cards: %w", err)
	}

	if err := pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (
				WHERE NOT $2 OR NOT EXISTS (
					SELECT 1 FROM public.vocab_hanzi_map vhm
					WHERE vhm.vocab_id = c.vocab_id
					  AND NOT EXISTS (
						SELECT 1 FROM public.cards hc
						WHERE hc.user_id = $1::uuid
						  AND hc.subject_type = 'hanzi'
						  AND hc.hanzi_literal = vhm.hanzi_char
						  AND hc.reps > 0
						  AND hc.stability >= $3
					  )
				)
			),
			COUNT(*) FILTER (
				WHERE $2 AND EXISTS (
					SELECT 1 FROM public.vocab_hanzi_map vhm
					WHERE vhm.vocab_id = c.vocab_id
					  AND NOT EXISTS (
						SELECT 1 FROM public.cards hc
						WHERE hc.user_id = $1::uuid
						  AND hc.subject_type = 'hanzi'
						  AND hc.hanzi_literal = vhm.hanzi_char
						  AND hc.reps > 0
						  AND hc.stability >= $3
					  )
				)
			)
		FROM public.cards c
		WHERE c.user_id = $1::uuid
		  AND c.subject_type = 'vocab'
		  AND c.state = 'new'
		  AND c.is_suspended = false
		  AND c.is_buried = false
		  AND c.facet NOT IN ('write', 'audio')
	`, userID, settings.EnforceHanziFirstGate, settings.HanziUnlockMinStab).Scan(
		&stats.VocabNewEligible,
		&stats.VocabNewGated,
	); err != nil {
		return stats, fmt.Errorf("falha ao contar elegibilidade Hanzi-First: %w", err)
	}

	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM public.review_logs rl JOIN public.cards c ON c.id = rl.card_id
		WHERE rl.user_id = $1::uuid AND rl.reviewed_at >= $2 AND c.facet <> 'write'
	`, userID, time.Now().UTC().Truncate(24*time.Hour)).Scan(&stats.ReviewedToday); err != nil {
		return stats, fmt.Errorf("falha ao contar revisões de hoje: %w", err)
	}

	stats.StreakDays, err = computeStreakDays(ctx, pool, userID)
	if err != nil {
		return stats, err
	}

	// Build HSK 1..7 progress
	levels := make([]HSKLevelProgress, 7)
	for lvl := int16(1); lvl <= 7; lvl++ {
		lbl := fmt.Sprintf("HSK %d", lvl)
		if lvl == 7 {
			lbl = "HSK 7-9"
		}
		levels[lvl-1] = HSKLevelProgress{Level: lvl, Label: lbl}
	}

	hRows, err := pool.Query(ctx, `
		SELECT
			h.hsk_level_min,
			COUNT(*),
			COUNT(*) FILTER (WHERE COALESCE(uc.has_card, false)),
			COUNT(*) FILTER (WHERE COALESCE(uc.is_ready, false))
		FROM public.hanzi h
		LEFT JOIN LATERAL (
			SELECT
				COUNT(*) > 0 AS has_card,
				COALESCE(BOOL_OR(c.reps > 0 AND c.stability >= $2), false) AS is_ready
			FROM public.cards c
			WHERE c.user_id = $1::uuid
			  AND c.subject_type = 'hanzi'
			  AND c.hanzi_literal = h.literal
		) uc ON true
		WHERE h.hsk_level_min BETWEEN 1 AND 7
		GROUP BY h.hsk_level_min
	`, userID, settings.HanziUnlockMinStab)
	if err != nil {
		return stats, fmt.Errorf("falha ao calcular progresso Hanzi HSK: %w", err)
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

	vRows, err := pool.Query(ctx, `
		SELECT
			s.hsk_level,
			COUNT(DISTINCT s.vocab_id),
			COUNT(DISTINCT c.vocab_id)
		FROM public.hsk_syllabus_entries s
		LEFT JOIN public.cards c
		  ON c.user_id = $1::uuid
		 AND c.subject_type = 'vocab'
		 AND c.vocab_id = s.vocab_id
		GROUP BY s.hsk_level
	`, userID)
	if err != nil {
		return stats, fmt.Errorf("falha ao calcular progresso Vocab HSK: %w", err)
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

	// Compute detailed FSRS analytics (retention, maturity, leeches, 14d forecast, 16-week heatmap)
	cardInputs, err := loadAnalyticsCardsPG(ctx, pool, userID)
	if err != nil {
		return stats, err
	}
	logInputs, err := loadAnalyticsLogsPG(ctx, pool, userID, time.Now().UTC().AddDate(0, 0, -120))
	if err != nil {
		return stats, err
	}
	stats.FSRS = ComputeFSRSAnalytics(time.Now().Local(), cardInputs, logInputs)
	return stats, nil
}

func loadAnalyticsCardsPG(ctx context.Context, pool *pgxpool.Pool, userID string) ([]AnalyticsCardInput, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			c.id::text,
			c.subject_type::text,
			c.state::text,
			CASE WHEN c.subject_type = 'hanzi' THEN COALESCE(c.hanzi_literal, '') ELSE COALESCE(v.simplified, '') END AS display_txt,
			CASE WHEN c.subject_type = 'hanzi' THEN COALESCE(h.pinyin_readings[1], '') ELSE COALESCE(v.pinyin, '') END AS pinyin_txt,
			c.due_at,
			c.stability,
			c.lapses
		FROM public.cards c
		LEFT JOIN public.vocab_items v ON v.id = c.vocab_id
		LEFT JOIN public.hanzi h ON h.literal = c.hanzi_literal
		WHERE c.user_id = $1::uuid AND c.is_suspended = false AND c.is_buried = false
		  AND c.facet NOT IN ('write', 'audio')
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar cards para analytics: %w", err)
	}
	defer rows.Close()

	var out []AnalyticsCardInput
	for rows.Next() {
		var item AnalyticsCardInput
		if err := rows.Scan(&item.CardID, &item.SubjectType, &item.State, &item.Display, &item.Pinyin, &item.DueAt, &item.Stability, &item.Lapses); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func loadAnalyticsLogsPG(ctx context.Context, pool *pgxpool.Pool, userID string, since time.Time) ([]AnalyticsLogInput, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			rl.reviewed_at,
			rl.rating,
			rl.state_before::text,
			COALESCE(c.subject_type::text, ''),
			rl.review_duration_ms
		FROM public.review_logs rl
		LEFT JOIN public.cards c ON c.id = rl.card_id
		WHERE rl.user_id = $1::uuid AND rl.reviewed_at >= $2 AND c.facet <> 'write'
	`, userID, since)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar review_logs para analytics: %w", err)
	}
	defer rows.Close()

	var out []AnalyticsLogInput
	for rows.Next() {
		var item AnalyticsLogInput
		if err := rows.Scan(&item.ReviewedAt, &item.Rating, &item.StateBefore, &item.SubjectType, &item.DurationMs); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func computeStreakDays(ctx context.Context, pool *pgxpool.Pool, userID string) (int, error) {
	rows, err := pool.Query(ctx, `
		SELECT DISTINCT date_trunc('day', reviewed_at AT TIME ZONE 'UTC')::date AS d
		FROM public.review_logs
		WHERE user_id = $1::uuid
		ORDER BY d DESC
		LIMIT 60
	`, userID)
	if err != nil {
		return 0, fmt.Errorf("falha ao calcular streak: %w", err)
	}
	defer rows.Close()

	var days []time.Time
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			return 0, err
		}
		days = append(days, d)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return domain.ComputeStreakDays(days, time.Now().UTC()), nil
}

// GetNextStudyCard selects the next card following Hanzi-First priorities.
func GetNextStudyCard(ctx context.Context, pool *pgxpool.Pool, userID, mode string, engine *dictionary.Engine, skip ...string) (*StudyCard, error) {
	settings, err := GetUserSettings(ctx, pool, userID)
	if err != nil {
		return nil, err
	}

	dayStart := time.Now().UTC().Truncate(24 * time.Hour)
	audio := mode == "audio"
	previous := ""
	if len(skip) > 0 {
		previous = skip[0]
	}
	var newHanziToday, newVocabToday, reviewsToday int
	if err := pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE state_before = 'new' AND subject_type = 'hanzi'),
			COUNT(*) FILTER (WHERE state_before = 'new' AND subject_type = 'vocab'),
			COUNT(*)
		FROM (
			SELECT rl.state_before, c.subject_type
			FROM public.review_logs rl JOIN public.cards c ON c.id = rl.card_id
			WHERE rl.user_id = $1::uuid AND rl.reviewed_at >= $2 AND rl.reviewed_at < $3
			  AND c.facet <> 'write' AND (c.facet = 'audio') = $4
			UNION ALL
			SELECT state, subject_type FROM public.cards
			WHERE id = NULLIF($5, '')::uuid AND user_id = $1::uuid AND facet <> 'write' AND (facet = 'audio') = $4
		) AS reviews
	`, userID, dayStart, dayStart.Add(24*time.Hour), audio, previous).Scan(&newHanziToday, &newVocabToday, &reviewsToday); err != nil {
		return nil, fmt.Errorf("falha ao contar revisões diárias: %w", err)
	}

	allowNewHanzi := (mode == "all" || mode == "hanzi") && newHanziToday < int(settings.DailyNewHanziLimit)
	allowNewVocab := (mode == "all" || mode == "vocab" || audio) && newVocabToday < int(settings.DailyNewVocabLimit)
	allowReview := reviewsToday < int(settings.DailyReviewLimit)

	var subjFilter string
	switch mode {
	case "hanzi":
		subjFilter = "AND c.subject_type = 'hanzi'"
	case "vocab", "audio":
		subjFilter = "AND c.subject_type = 'vocab'"
	}

	// Candidate selection ordered strictly by priority:
	// 1. Due learning/relearning (hanzi first)
	// 2. Due review (hanzi first)
	// 3. New hanzi (within daily limit)
	// 4. Eligible new vocab (within daily limit & Hanzi-First gate)
	// 5. Learn-ahead learning/relearning within 15 minutes
	query := fmt.Sprintf(`
		SELECT
			c.id::text,
			c.user_id::text,
			c.subject_type::text,
			COALESCE(c.hanzi_literal, ''),
			COALESCE(c.vocab_id::text, ''),
			COALESCE(c.sentence_id::text, ''),
			c.facet::text,
			c.state::text,
			c.due_at,
			c.stability,
			c.difficulty,
			c.elapsed_days,
			c.scheduled_days,
			c.reps,
			c.lapses,
			c.learning_step,
			c.last_review_at,
			c.is_suspended,
			c.is_buried,
			c.created_at,
			c.updated_at,
			COUNT(*) OVER (),
			COUNT(*) FILTER (WHERE c.state = 'new') OVER (),
			COUNT(*) FILTER (WHERE c.state = 'review') OVER ()
		FROM public.cards c
		LEFT JOIN public.hanzi h ON c.subject_type = 'hanzi' AND h.literal = c.hanzi_literal
		LEFT JOIN public.vocab_items v ON c.subject_type = 'vocab' AND v.id = c.vocab_id
		WHERE c.user_id = $1::uuid
		  AND c.is_suspended = false
		  AND c.is_buried = false
		  AND c.facet <> 'write' AND (c.facet = 'audio') = $7
		  AND c.id IS DISTINCT FROM NULLIF($8, '')::uuid
		  %s
		  AND (
			(c.state IN ('learning', 'relearning') AND c.due_at <= now() + interval '15 minutes')
			OR ($2 AND c.state = 'review' AND c.due_at <= now())
			OR ($3 AND c.subject_type = 'hanzi' AND c.state = 'new')
			OR ($4 AND c.subject_type = 'vocab' AND c.state = 'new' AND (
				NOT $5 OR NOT EXISTS (
					SELECT 1 FROM public.vocab_hanzi_map vhm
					WHERE vhm.vocab_id = c.vocab_id
					  AND NOT EXISTS (
						SELECT 1 FROM public.cards hc
						WHERE hc.user_id = $1::uuid
						  AND hc.subject_type = 'hanzi'
						  AND hc.hanzi_literal = vhm.hanzi_char
						  AND hc.reps > 0
						  AND hc.stability >= $6
					  )
				)
			))
		  )
		ORDER BY
			CASE
				WHEN c.state IN ('learning', 'relearning') AND c.due_at <= now() THEN 1
				WHEN c.state = 'review' AND c.due_at <= now() THEN 2
				WHEN c.state = 'new' AND c.subject_type = 'hanzi' THEN 3
				WHEN c.state = 'new' AND c.subject_type = 'vocab' THEN 4
				ELSE 5
			END ASC,
			CASE WHEN c.subject_type = 'hanzi' THEN 0 ELSE 1 END ASC,
			CASE WHEN c.facet = 'audio' THEN random() END,
			CASE WHEN c.state = 'new' AND c.learning_step > 0 THEN 0 ELSE COALESCE(h.hsk_level_min, v.hsk_level_min, 99) END ASC,
			c.due_at ASC,
			c.created_at ASC
		LIMIT 1
	`, subjFilter)

	var pending, pendingNew, pendingReview int
	card, err := scanCardRow(pool.QueryRow(ctx, query,
		userID, allowReview, allowNewHanzi, allowNewVocab, settings.EnforceHanziFirstGate, settings.HanziUnlockMinStab, audio, previous),
		&pending, &pendingNew, &pendingReview)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("falha ao buscar próximo card: %w", err)
	}

	sc := &StudyCard{
		Card:     card,
		Previews: srs.NewScheduler(settings.FSRSWeights, settings.DesiredRetention).PreviewRatings(card, time.Now()),
	}
	if audio {
		sc.Pending = domain.CapAudioPending(settings, pending, pendingNew, pendingReview, newVocabToday, reviewsToday)
	}

	knownSnap, snapErr := LoadUserKnownSnapshot(ctx, pool, userID)
	if snapErr != nil {
		log.Printf("[srs] aviso: falha ao carregar snapshot conhecido de %s: %v", userID, snapErr)
	}

	if card.SubjectType == domain.CardSubjectHanzi {
		hd, err := GetHanziDetail(ctx, pool, userID, card.HanziLiteral)
		if err != nil {
			return nil, err
		}
		sc.Hanzi = &hd
		if confs, err := GetConfusablesForHanzi(ctx, pool, userID, card.HanziLiteral); err != nil {
			log.Printf("[srs] aviso: falha ao carregar sósias de %s: %v", card.HanziLiteral, err)
		} else {
			sc.Confusables = confs
		}
		if exs, err := FindIPlusOneSentences(ctx, pool, card.HanziLiteral, knownSnap, 2); err != nil {
			log.Printf("[srs] aviso: falha ao buscar exemplos de %s: %v", card.HanziLiteral, err)
		} else {
			sc.Examples = exs
		}
	} else {
		vp, err := loadStudyVocabPayload(ctx, pool, userID, card.VocabID, engine)
		if err != nil {
			return nil, err
		}
		sc.Vocab = vp
		if exs, err := FindIPlusOneSentences(ctx, pool, vp.Simplified, knownSnap, 2); err != nil {
			log.Printf("[srs] aviso: falha ao buscar exemplos de %s: %v", vp.Simplified, err)
		} else {
			sc.Examples = exs
		}
	}

	if card.SentenceID != "" {
		sent, err := loadSentenceByID(ctx, pool, card.SentenceID)
		if err == nil {
			sc.Sentence = &sent
		}
	}

	return sc, nil
}

func loadStudyVocabPayload(ctx context.Context, pool *pgxpool.Pool, userID, vocabID string, engine *dictionary.Engine) (*StudyVocabPayload, error) {
	var vp StudyVocabPayload
	var posCodes []string
	var audioKey string
	err := pool.QueryRow(ctx, `
		SELECT
			id::text,
			simplified,
			traditional,
			pinyin,
			COALESCE(pinyin_numbered, ''),
			COALESCE(zhuyin, ''),
			pos_tags,
			meanings_en,
			meanings_pt,
			COALESCE(hsk_level_min, 0),
			COALESCE(audio_storage_key, '')
		FROM public.vocab_items
		WHERE id = $1::uuid
	`, vocabID).Scan(
		&vp.VocabID,
		&vp.Simplified,
		&vp.Traditional,
		&vp.Pinyin,
		&vp.PinyinNumbered,
		&vp.Zhuyin,
		&posCodes,
		&vp.MeaningsEN,
		&vp.MeaningsPT,
		&vp.HSKLevelMin,
		&audioKey,
	)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar vocab %s para revisão: %w", vocabID, err)
	}

	vp.Syllables = dictionary.SplitSyllablesWithTones(vp.Pinyin, vp.PinyinNumbered)
	vp.PoS = dictionary.DescribePoS(posCodes)
	vp.AudioURL = dictionary.AudioURLFromKey(audioKey)

	if engine != nil {
		snap, snapErr := LoadUserKnownSnapshot(ctx, pool, userID)
		if snapErr != nil {
			log.Printf("[srs] aviso: snapshot conhecido indisponível para %s: %v", vp.Simplified, snapErr)
		}
		_, hl, _, _ := engine.LookupWord(vp.Simplified, snap)
		vp.HanziBreakdown = hl
	}
	return &vp, nil
}

func loadSentenceByID(ctx context.Context, pool *pgxpool.Pool, sentenceID string) (domain.Sentence, error) {
	var s domain.Sentence
	var srcType string
	err := pool.QueryRow(ctx, `
		SELECT
			id::text,
			COALESCE(user_id::text, ''),
			COALESCE(target_hanzi, ''),
			COALESCE(target_vocab_id::text, ''),
			chinese_text,
			COALESCE(target_word_text, ''),
			COALESCE(target_pos, ''),
			COALESCE(pinyin_text, ''),
			COALESCE(translation_text, ''),
			src_type_cast.source_type::text,
			COALESCE(source_title, ''),
			COALESCE(source_url, ''),
			created_at
		FROM public.sentences src_type_cast
		WHERE id = $1::uuid
	`, sentenceID).Scan(
		&s.ID, &s.UserID, &s.TargetHanzi, &s.TargetVocabID,
		&s.ChineseText, &s.TargetWordText, &s.TargetPoS,
		&s.PinyinText, &s.TranslationText, &srcType,
		&s.SourceTitle, &s.SourceURL, &s.CreatedAt,
	)
	s.SourceType = domain.MiningSourceType(srcType)
	return s, err
}

// SubmitCardReview executes an atomic FSRS review transaction and writes an immutable review_log.
func SubmitCardReview(ctx context.Context, pool *pgxpool.Pool, userID, cardID string, rating srs.Rating, durationMs int32, attempts ...domain.ReviewAttempt) (domain.Card, error) {
	settings, err := GetUserSettings(ctx, pool, userID)
	if err != nil {
		return domain.Card{}, err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return domain.Card{}, fmt.Errorf("falha ao iniciar transação de revisão: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	card, err := scanCardRow(tx.QueryRow(ctx, `
		SELECT
			id::text, user_id::text, subject_type::text,
			COALESCE(hanzi_literal, ''), COALESCE(vocab_id::text, ''), COALESCE(sentence_id::text, ''),
			facet::text, state::text, due_at, stability, difficulty,
			elapsed_days, scheduled_days, reps, lapses, learning_step,
			last_review_at, is_suspended, is_buried, created_at, updated_at
		FROM public.cards
		WHERE id = $1::uuid AND user_id = $2::uuid
		FOR UPDATE
	`, cardID, userID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Card{}, domain.ErrNotFound
		}
		return domain.Card{}, fmt.Errorf("falha ao bloquear card para revisão: %w", err)
	}

	reviewID := ""
	if len(attempts) > 0 {
		attempt := attempts[0]
		var alreadySaved bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM public.review_logs WHERE id = $1::uuid AND card_id = $2::uuid AND user_id = $3::uuid)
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
	sched := srs.NewScheduler(settings.FSRSWeights, settings.DesiredRetention)
	res, err := sched.Review(card, rating, time.Now().UTC(), durationMs)
	if err != nil {
		return domain.Card{}, err
	}

	_, err = tx.Exec(ctx, `
		UPDATE public.cards
		SET
			state          = $2::fsrs_state,
			due_at         = $3,
			stability      = $4,
			difficulty     = $5,
			elapsed_days   = $6,
			scheduled_days = $7,
			reps           = $8,
			lapses         = $9,
			learning_step  = $10,
			last_review_at = $11,
			updated_at     = $12
		WHERE id = $1::uuid
	`, res.Card.ID, string(res.Card.State), res.Card.DueAt, res.Card.Stability, res.Card.Difficulty,
		res.Card.ElapsedDays, res.Card.ScheduledDays, res.Card.Reps, res.Card.Lapses,
		res.Card.LearningStep, res.Card.LastReviewAt, res.Card.UpdatedAt)
	if err != nil {
		return domain.Card{}, fmt.Errorf("falha ao atualizar estado FSRS do card: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO public.review_logs (
			id, card_id, user_id, rating, state_before,
			stability_before, difficulty_before,
			elapsed_days, scheduled_days, review_duration_ms, reviewed_at
		)
		VALUES (
			COALESCE(NULLIF($11, '')::uuid, gen_random_uuid()), $1::uuid, $2::uuid, $3, $4::fsrs_state,
			$5, $6,
			$7, $8, $9, $10
		)
	`, res.ReviewLog.CardID, res.ReviewLog.UserID, res.ReviewLog.Rating, string(res.ReviewLog.StateBefore),
		res.ReviewLog.StabilityBefore, res.ReviewLog.DifficultyBefore,
		res.ReviewLog.ElapsedDays, res.ReviewLog.ScheduledDays, res.ReviewLog.ReviewDurationMs, res.ReviewLog.ReviewedAt, reviewID)
	if err != nil {
		return domain.Card{}, fmt.Errorf("falha ao gravar review_log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Card{}, fmt.Errorf("falha ao confirmar revisão: %w", err)
	}
	return res.Card, nil
}

// UnlockHSKBatch activates the next batchSize Hanzi or Vocab items for a given HSK level (1..7).
func UnlockHSKBatch(ctx context.Context, pool *pgxpool.Pool, userID string, hskLevel int16, target string, batchSize int) (int, int, error) {
	if hskLevel < 1 || hskLevel > 7 || batchSize <= 0 {
		return 0, 0, fmt.Errorf("%w: parâmetros inválidos para destravar HSK", domain.ErrInvalidInput)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("falha ao iniciar transação UnlockHSKBatch: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	hanziFacets, vocabFacets, enforceGate, err := loadUserCardPrefsTx(ctx, tx, userID)
	if err != nil {
		return 0, 0, err
	}
	if len(hanziFacets) == 0 {
		hanziFacets = []string{"meaning"}
	}
	if len(vocabFacets) == 0 {
		vocabFacets = []string{"meaning"}
	}

	hanziCreated := 0
	vocabCreated := 0

	if target == "hanzi" {
		rows, err := tx.Query(ctx, `
			SELECT h.literal
			FROM public.hanzi h
			WHERE h.hsk_level_min = $1
			  AND NOT EXISTS (
				SELECT 1 FROM public.cards c
				WHERE c.user_id = $2::uuid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
				  AND c.facet <> 'write'
			  )
			ORDER BY h.is_standalone_word DESC, h.frequency_rank ASC NULLS LAST, h.literal ASC
			LIMIT $3
		`, hskLevel, userID, batchSize)
		if err != nil {
			return 0, 0, fmt.Errorf("falha ao buscar Hanzi HSK %d: %w", hskLevel, err)
		}
		var literals []string
		for rows.Next() {
			var lit string
			if err := rows.Scan(&lit); err != nil {
				rows.Close()
				return 0, 0, err
			}
			literals = append(literals, lit)
		}
		rows.Close()

		for _, lit := range literals {
			createdAny := false
			for _, f := range hanziFacets {
				tag, err := tx.Exec(ctx, `
					INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet)
					VALUES ($1::uuid, 'hanzi', $2, $3::card_facet)
					ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING
				`, userID, lit, f)
				if err != nil {
					return 0, 0, fmt.Errorf("falha ao inserir card hanzi %s: %w", lit, err)
				}
				if tag.RowsAffected() > 0 {
					createdAny = true
				}
			}
			if createdAny {
				hanziCreated++
			}
		}
	} else {
		rows, err := tx.Query(ctx, `
			SELECT sub.vocab_id
			FROM (
				SELECT DISTINCT ON (s.vocab_id) s.vocab_id::text AS vocab_id, s.deck_order
				FROM public.hsk_syllabus_entries s
				WHERE s.hsk_level = $1
				  AND NOT EXISTS (
					SELECT 1 FROM public.cards c
					WHERE c.user_id = $2::uuid AND c.subject_type = 'vocab' AND c.vocab_id = s.vocab_id
				  )
				ORDER BY s.vocab_id, s.deck_order ASC
			) sub
			ORDER BY sub.deck_order ASC
			LIMIT $3
		`, hskLevel, userID, batchSize)
		if err != nil {
			return 0, 0, fmt.Errorf("falha ao buscar Vocab HSK %d: %w", hskLevel, err)
		}
		var vocabIDs []string
		for rows.Next() {
			var vid string
			if err := rows.Scan(&vid); err != nil {
				rows.Close()
				return 0, 0, err
			}
			vocabIDs = append(vocabIDs, vid)
		}
		rows.Close()

		for _, vid := range vocabIDs {
			createdAny := false
			for _, f := range vocabFacets {
				tag, err := tx.Exec(ctx, `
					INSERT INTO public.cards (user_id, subject_type, vocab_id, facet)
					VALUES ($1::uuid, 'vocab', $2::uuid, $3::card_facet)
					ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING
				`, userID, vid, f)
				if err != nil {
					return 0, 0, fmt.Errorf("falha ao inserir card vocab %s: %w", vid, err)
				}
				if tag.RowsAffected() > 0 {
					createdAny = true
				}
			}
			if createdAny {
				vocabCreated++
			}

			if enforceGate {
				hRows, err := tx.Query(ctx, `
					SELECT DISTINCT vhm.hanzi_char
					FROM public.vocab_hanzi_map vhm
					WHERE vhm.vocab_id = $1::uuid
					  AND NOT EXISTS (
						SELECT 1 FROM public.cards hc
						WHERE hc.user_id = $2::uuid AND hc.subject_type = 'hanzi' AND hc.hanzi_literal = vhm.hanzi_char
					  )
				`, vid, userID)
				if err != nil {
					return 0, 0, err
				}
				var missingLits []string
				for hRows.Next() {
					var lit string
					if err := hRows.Scan(&lit); err == nil {
						missingLits = append(missingLits, lit)
					}
				}
				hRows.Close()

				for _, lit := range missingLits {
					createdH := false
					for _, hf := range hanziFacets {
						tag, err := tx.Exec(ctx, `
							INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet)
							VALUES ($1::uuid, 'hanzi', $2, $3::card_facet)
							ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING
						`, userID, lit, hf)
						if err != nil {
							return 0, 0, err
						}
						if tag.RowsAffected() > 0 {
							createdH = true
						}
					}
					if createdH {
						hanziCreated++
					}
				}
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, 0, fmt.Errorf("falha ao confirmar UnlockHSKBatch: %w", err)
	}
	return hanziCreated, vocabCreated, nil
}

// ListUserCards lists cards for the Collection Explorer with search, filter, and Hanzi-First gate status.
func ListUserCards(ctx context.Context, pool *pgxpool.Pool, userID, search, filter string, limit int) ([]CollectionItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	settings, err := GetUserSettings(ctx, pool, userID)
	if err != nil {
		return nil, err
	}

	q := strings.TrimSpace(search)
	likePat := "%" + q + "%"

	rows, err := pool.Query(ctx, `
		SELECT
			c.id::text,
			c.subject_type::text,
			c.facet::text,
			COALESCE(c.hanzi_literal, v.simplified, ''),
			COALESCE(h.traditional, v.traditional, ''),
			COALESCE(h.pinyin_readings[1], v.pinyin, ''),
			COALESCE(h.meanings_en[1], v.meanings_en[1], ''),
			COALESCE(v.pos_tags, h.pos_tags, '{}'::text[]),
			c.state::text,
			c.stability,
			c.reps,
			c.lapses,
			c.due_at,
			COALESCE((
				SELECT array_agg(DISTINCT vhm.hanzi_char)
				FROM public.vocab_hanzi_map vhm
				WHERE c.subject_type = 'vocab'
				  AND vhm.vocab_id = c.vocab_id
				  AND $3
				  AND NOT EXISTS (
					SELECT 1 FROM public.cards hc
					WHERE hc.user_id = $1::uuid
					  AND hc.subject_type = 'hanzi'
					  AND hc.hanzi_literal = vhm.hanzi_char
					  AND hc.reps > 0
					  AND hc.stability >= $4
				  )
			), '{}'::text[]) AS missing_hanzi
		FROM public.cards c
		LEFT JOIN public.hanzi h ON c.subject_type = 'hanzi' AND h.literal = c.hanzi_literal
		LEFT JOIN public.vocab_items v ON c.subject_type = 'vocab' AND v.id = c.vocab_id
		WHERE c.user_id = $1::uuid
		  AND c.facet <> 'write' AND (c.facet = 'audio') = ($6 = 'audio')
		  AND ($2 = '' OR COALESCE(c.hanzi_literal, v.simplified, '') ILIKE $5 OR COALESCE(h.pinyin_readings[1], v.pinyin, '') ILIKE $5 OR COALESCE(h.meanings_en[1], v.meanings_en[1], '') ILIKE $5)
		  AND (
			$6 = 'all' OR $6 = ''
			OR ($6 = 'hanzi' AND c.subject_type = 'hanzi')
			OR ($6 IN ('vocab', 'audio') AND c.subject_type = 'vocab')
			OR ($6 = 'gated' AND c.subject_type = 'vocab' AND $3 AND EXISTS (
				SELECT 1 FROM public.vocab_hanzi_map vhm
				WHERE vhm.vocab_id = c.vocab_id
				  AND NOT EXISTS (
					SELECT 1 FROM public.cards hc
					WHERE hc.user_id = $1::uuid
					  AND hc.subject_type = 'hanzi'
					  AND hc.hanzi_literal = vhm.hanzi_char
					  AND hc.reps > 0
					  AND hc.stability >= $4
				  )
			))
		  )
		ORDER BY c.created_at DESC
		LIMIT $7
	`, userID, q, settings.EnforceHanziFirstGate, settings.HanziUnlockMinStab, likePat, filter, limit)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar coleção de cards: %w", err)
	}
	defer rows.Close()

	var items []CollectionItem
	for rows.Next() {
		var it CollectionItem
		var subj, facet, state string
		if err := rows.Scan(
			&it.CardID, &subj, &facet,
			&it.DisplayText, &it.Traditional, &it.Pinyin, &it.MeaningPreview, &it.PoSTags,
			&state, &it.Stability, &it.Reps, &it.Lapses, &it.DueAt, &it.MissingHanzi,
		); err != nil {
			return nil, fmt.Errorf("falha ao ler item da coleção: %w", err)
		}
		it.SubjectType = domain.CardSubjectType(subj)
		it.Facet = domain.CardFacet(facet)
		it.State = domain.FSRSState(state)
		it.GateBlocked = len(it.MissingHanzi) > 0
		items = append(items, it)
	}
	return items, rows.Err()
}

// DeleteCard removes a user's FSRS card and returns its Hanzi literal if applicable (for cache invalidation).
func DeleteCard(ctx context.Context, pool *pgxpool.Pool, userID, cardID string) (string, error) {
	var hanziLit string
	err := pool.QueryRow(ctx, `
		DELETE FROM public.cards
		WHERE id = $1::uuid AND user_id = $2::uuid
		RETURNING COALESCE(hanzi_literal, '')
	`, cardID, userID).Scan(&hanziLit)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrNotFound
		}
		return "", fmt.Errorf("falha ao remover card %s: %w", cardID, err)
	}
	return hanziLit, nil
}

func scanCardRow(row pgx.Row, extra ...any) (domain.Card, error) {
	var c domain.Card
	var subj, facet, state string
	dest := []any{
		&c.ID, &c.UserID, &subj, &c.HanziLiteral, &c.VocabID, &c.SentenceID,
		&facet, &state, &c.DueAt, &c.Stability, &c.Difficulty,
		&c.ElapsedDays, &c.ScheduledDays, &c.Reps, &c.Lapses, &c.LearningStep,
		&c.LastReviewAt, &c.IsSuspended, &c.IsBuried, &c.CreatedAt, &c.UpdatedAt,
	}
	err := row.Scan(append(dest, extra...)...)
	c.SubjectType = domain.CardSubjectType(subj)
	c.Facet = domain.CardFacet(facet)
	c.State = domain.FSRSState(state)
	return c, err
}
