package localdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// MineHanzi inserts/ensures a Hanzi card + optional sentence locally and queues outbox events atomically.
func (s *Store) MineHanzi(ctx context.Context, userID string, req supabase.MineHanziRequest, fallback *domain.Hanzi) (supabase.MineHanziResult, error) {
	var res supabase.MineHanziResult
	lit, err := domain.ValidateSingleHanzi(req.Literal)
	if err != nil {
		return res, err
	}
	res.Literal = lit

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := ensureHanziLocalTx(ctx, tx, lit, fallback); err != nil {
		return res, err
	}

	hFacets, _, _, err := loadUserPrefsLocalTx(ctx, tx, userID)
	if err != nil {
		return res, err
	}
	if len(req.Facets) > 0 {
		hFacets = domain.SanitizeFacets(req.Facets)
	}
	if len(hFacets) == 0 {
		hFacets = []string{"meaning"}
	}

	var sentenceID string
	if strings.TrimSpace(req.SentenceText) != "" && needsSentenceForSubjectTx(ctx, tx, userID, domain.CardSubjectHanzi, lit, "", hFacets) {
		sid, err := insertSentenceLocalTx(ctx, tx, userID, lit, "", req.SentenceText, lit, "", "", req.Translation, req.SourceType, req.SourceTitle, req.SourceURL)
		if err != nil {
			return res, err
		}
		sentenceID = sid
		res.SentenceID = sid
	}

	for _, f := range hFacets {
		cid, created, err := ensureUniqueFacetCardLocalTx(ctx, tx, domain.Card{
			ID:           newUUID(),
			UserID:       userID,
			SubjectType:  domain.CardSubjectHanzi,
			HanziLiteral: lit,
			SentenceID:   sentenceID,
			Facet:        domain.CardFacet(f),
			State:        domain.FSRSStateNew,
			LearningStep: 1,
			DueAt:        time.Now().UTC(),
		})
		if err != nil {
			return res, err
		}
		if created {
			res.Created++
		}
		if cid != "" {
			res.CardIDs = append(res.CardIDs, cid)
		}
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

// MineVocab promotes a word to vocab_items if needed, creates vocab card(s) + sentence, and queues missing Hanzi.
func (s *Store) MineVocab(ctx context.Context, userID string, req supabase.MineVocabRequest, engine *dictionary.Engine) (supabase.MineVocabResult, error) {
	var res supabase.MineVocabResult
	simp := strings.TrimSpace(req.Simplified)
	if simp == "" || len(domain.ExtractHanziRunes(simp)) == 0 {
		return res, fmt.Errorf("%w: simplified deve conter caracteres Hanzi", domain.ErrInvalidInput)
	}
	res.Simplified = simp

	trad := strings.TrimSpace(req.Traditional)
	pinyin := strings.TrimSpace(req.Pinyin)
	pinyinNum := ""
	zhuyin := ""
	posTags := req.PoSTags
	meanings := req.MeaningsEN

	var lookedUp *dictionary.WordLayer
	var hanziLayers []dictionary.HanziLayer
	if engine != nil {
		w, hl, posList, ok := engine.LookupWord(simp, nil)
		if ok && w != nil {
			lookedUp = w
			hanziLayers = hl
			if trad == "" {
				trad = w.Traditional
			}
			if pinyin == "" {
				pinyin = w.Pinyin
			}
			pinyinNum = w.PinyinNumbered
			zhuyin = w.Zhuyin
			if len(posTags) == 0 {
				for _, p := range posList {
					posTags = append(posTags, p.Code)
				}
			}
			if len(meanings) == 0 {
				meanings = w.MeaningsEN
			}
		}
	}
	if trad == "" {
		trad = simp
	}
	if pinyin == "" {
		pinyin = simp
	}
	if pinyinNum == "" {
		pinyinNum = dictionary.MarksToNumbered(pinyin)
	}
	if posTags == nil {
		posTags = []string{}
	}
	if meanings == nil {
		meanings = []string{}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	hanziByLit := make(map[string]*domain.Hanzi)
	for _, hl := range hanziLayers {
		hanziByLit[hl.Literal] = &domain.Hanzi{
			Literal:        hl.Literal,
			Traditional:    hl.Traditional,
			PinyinReadings: hl.PinyinReadings,
			MeaningsEN:     hl.MeaningsEN,
			Radical:        hl.Radical,
			StrokeCount:    hl.StrokeCount,
			Decomposition:  hl.Decomposition,
		}
	}
	runes := domain.ExtractHanziRunes(simp)
	for _, r := range runes {
		lit := string(r)
		if err := ensureHanziLocalTx(ctx, tx, lit, hanziByLit[lit]); err != nil {
			return res, err
		}
	}

	var vocabID string
	if lookedUp != nil && lookedUp.VocabID != "" {
		vocabID = lookedUp.VocabID
	} else {
		var existingID string
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM vocab_items WHERE simplified = ? ORDER BY hsk_level_min ASC LIMIT 1
		`, simp).Scan(&existingID)
		if err == nil {
			vocabID = existingID
		} else {
			if engine != nil && lookedUp == nil {
				return res, fmt.Errorf("%w: palavra %q não consta no catálogo do dicionário", domain.ErrNotFound, simp)
			}
			vocabID = newUUID()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO vocab_items (
					id, simplified, traditional, pinyin, pinyin_numbered, zhuyin,
					pos_tags, meanings_en, meanings_pt
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '[]')
			`, vocabID, simp, trad, pinyin, pinyinNum, zhuyin,
				marshalJSONString(posTags), marshalJSONString(meanings)); err != nil {
				return res, fmt.Errorf("falha ao inserir vocab_items SQLite: %w", err)
			}
			var chars []string
			for posIdx, r := range runes {
				ch := string(r)
				chars = append(chars, ch)
				if _, err := tx.ExecContext(ctx, `
					INSERT OR IGNORE INTO vocab_hanzi_map (vocab_id, position, hanzi_char) VALUES (?, ?, ?)
				`, vocabID, posIdx, ch); err != nil {
					return res, err
				}
			}
			if err := enqueueOutboxTx(ctx, tx, outboxEvent{
				EntityType: "vocab",
				EntityID:   vocabID,
				Op:         "upsert",
				Payload: map[string]any{
					"id":              vocabID,
					"simplified":      simp,
					"traditional":     trad,
					"pinyin":          pinyin,
					"pinyin_numbered": pinyinNum,
					"zhuyin":          zhuyin,
					"pos_tags":        posTags,
					"meanings_en":     meanings,
					"hanzi_chars":     chars,
				},
			}); err != nil {
				return res, err
			}
		}
	}
	res.VocabID = vocabID

	hFacets, vFacets, enforceGate, err := loadUserPrefsLocalTx(ctx, tx, userID)
	if err != nil {
		return res, err
	}
	if len(req.Facets) > 0 {
		vFacets = domain.SanitizeFacets(req.Facets)
	}
	if len(vFacets) == 0 {
		vFacets = []string{"meaning"}
	}

	var sentenceID string
	if strings.TrimSpace(req.SentenceText) != "" && needsSentenceForSubjectTx(ctx, tx, userID, domain.CardSubjectVocab, "", vocabID, vFacets) {
		sid, err := insertSentenceLocalTx(ctx, tx, userID, "", vocabID, req.SentenceText, simp, req.TargetPoS, pinyin, req.Translation, req.SourceType, req.SourceTitle, req.SourceURL)
		if err != nil {
			return res, err
		}
		sentenceID = sid
		res.SentenceID = sid
	}

	for _, f := range vFacets {
		cid, created, err := ensureUniqueFacetCardLocalTx(ctx, tx, domain.Card{
			ID:           newUUID(),
			UserID:       userID,
			SubjectType:  domain.CardSubjectVocab,
			VocabID:      vocabID,
			SentenceID:   sentenceID,
			Facet:        domain.CardFacet(f),
			State:        domain.FSRSStateNew,
			LearningStep: 1,
			DueAt:        time.Now().UTC(),
		})
		if err != nil {
			return res, err
		}
		if created {
			res.Created++
		}
		if cid != "" {
			res.CardIDs = append(res.CardIDs, cid)
		}
	}

	shouldEnqueue := enforceGate
	if req.EnqueueMissingHanzi != nil {
		shouldEnqueue = *req.EnqueueMissingHanzi
	}
	if shouldEnqueue {
		if len(hFacets) == 0 {
			hFacets = []string{"meaning"}
		}
		seenLit := make(map[string]struct{}, len(runes))
		for _, r := range runes {
			lit := string(r)
			if _, ok := seenLit[lit]; ok {
				continue
			}
			seenLit[lit] = struct{}{}

			var cnt int
			if err := tx.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM cards WHERE user_id = ? AND subject_type = 'hanzi' AND hanzi_literal = ?
			`, userID, lit).Scan(&cnt); err != nil {
				return res, err
			}
			if cnt > 0 {
				continue
			}

			queued := false
			for _, hf := range hFacets {
				_, created, err := ensureUniqueFacetCardLocalTx(ctx, tx, domain.Card{
					ID:           newUUID(),
					UserID:       userID,
					SubjectType:  domain.CardSubjectHanzi,
					HanziLiteral: lit,
					Facet:        domain.CardFacet(hf),
					State:        domain.FSRSStateNew,
					LearningStep: 1,
					DueAt:        time.Now().UTC(),
				})
				if err != nil {
					return res, err
				}
				if created {
					queued = true
				}
			}
			if queued {
				res.EnqueuedHanzi = append(res.EnqueuedHanzi, lit)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}

	if engine != nil && (lookedUp == nil || lookedUp.VocabID == "") {
		engine.RegisterVocab(domain.VocabItem{
			ID:             vocabID,
			Simplified:     simp,
			Traditional:    trad,
			Pinyin:         pinyin,
			PinyinNumbered: pinyinNum,
			Zhuyin:         zhuyin,
			PoSTags:        posTags,
			MeaningsEN:     meanings,
			MeaningsPT:     []string{},
		})
	}
	return res, nil
}

// GetDashboardStats computes queue sizes, today's activity, and HSK 1..7-9 progress from local SQLite.

// UnlockHSKBatch activates up to batchSize Hanzi or Vocab items for HSK level 1..7 in SQLite + outbox.
func (s *Store) UnlockHSKBatch(ctx context.Context, userID string, hskLevel int16, target string, batchSize int) (int, int, error) {
	if hskLevel < 1 || hskLevel > 7 || batchSize <= 0 {
		return 0, 0, fmt.Errorf("%w: parâmetros inválidos para destravar HSK", domain.ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	hFacets, vFacets, enforceGate, err := loadUserPrefsLocalTx(ctx, tx, userID)
	if err != nil {
		return 0, 0, err
	}
	if len(hFacets) == 0 {
		hFacets = []string{"meaning"}
	}
	if len(vFacets) == 0 {
		vFacets = []string{"meaning"}
	}

	hanziCreated, vocabCreated := 0, 0
	now := time.Now().UTC()

	if target == "hanzi" {
		rows, err := tx.QueryContext(ctx, `
			SELECT h.literal
			FROM hanzi h
			WHERE h.hsk_level_min = ?
			  AND NOT EXISTS (
				SELECT 1 FROM cards c
				WHERE c.user_id = ? AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
			  )
			ORDER BY h.is_standalone_word DESC,
			         CASE WHEN h.frequency_rank = 0 THEN 9999999 ELSE h.frequency_rank END ASC,
			         h.literal ASC
			LIMIT ?
		`, hskLevel, userID, batchSize)
		if err != nil {
			return 0, 0, err
		}
		var lits []string
		for rows.Next() {
			var lit string
			if err := rows.Scan(&lit); err == nil {
				lits = append(lits, lit)
			}
		}
		rows.Close()

		for _, lit := range lits {
			added := false
			for _, f := range hFacets {
				_, created, err := insertCardLocalTx(ctx, tx, domain.Card{
					ID:           newUUID(),
					UserID:       userID,
					SubjectType:  domain.CardSubjectHanzi,
					HanziLiteral: lit,
					Facet:        domain.CardFacet(f),
					State:        domain.FSRSStateNew,
					DueAt:        now,
				})
				if err != nil {
					return 0, 0, err
				}
				if created {
					added = true
				}
			}
			if added {
				hanziCreated++
			}
		}
	} else {
		rows, err := tx.QueryContext(ctx, `
			SELECT sub.vocab_id
			FROM (
				SELECT s.vocab_id, MIN(s.deck_order) AS ord
				FROM hsk_syllabus_entries s
				WHERE s.hsk_level = ?
				  AND NOT EXISTS (
					SELECT 1 FROM cards c
					WHERE c.user_id = ? AND c.subject_type = 'vocab' AND c.vocab_id = s.vocab_id
				  )
				GROUP BY s.vocab_id
			) sub
			ORDER BY sub.ord ASC
			LIMIT ?
		`, hskLevel, userID, batchSize)
		if err != nil {
			return 0, 0, err
		}
		var vids []string
		for rows.Next() {
			var vid string
			if err := rows.Scan(&vid); err == nil {
				vids = append(vids, vid)
			}
		}
		rows.Close()

		for _, vid := range vids {
			addedV := false
			for _, f := range vFacets {
				_, created, err := insertCardLocalTx(ctx, tx, domain.Card{
					ID:          newUUID(),
					UserID:      userID,
					SubjectType: domain.CardSubjectVocab,
					VocabID:     vid,
					Facet:       domain.CardFacet(f),
					State:       domain.FSRSStateNew,
					DueAt:       now,
				})
				if err != nil {
					return 0, 0, err
				}
				if created {
					addedV = true
				}
			}
			if addedV {
				vocabCreated++
			}
			if enforceGate {
				hRows, err := tx.QueryContext(ctx, `
					SELECT DISTINCT vhm.hanzi_char
					FROM vocab_hanzi_map vhm
					WHERE vhm.vocab_id = ?
					  AND NOT EXISTS (
						SELECT 1 FROM cards hc
						WHERE hc.user_id = ? AND hc.subject_type = 'hanzi' AND hc.hanzi_literal = vhm.hanzi_char
					  )
				`, vid, userID)
				if err != nil {
					return 0, 0, err
				}
				var missing []string
				for hRows.Next() {
					var lit string
					if err := hRows.Scan(&lit); err == nil {
						missing = append(missing, lit)
					}
				}
				hRows.Close()

				for _, lit := range missing {
					addedH := false
					for _, hf := range hFacets {
						_, created, err := insertCardLocalTx(ctx, tx, domain.Card{
							ID:           newUUID(),
							UserID:       userID,
							SubjectType:  domain.CardSubjectHanzi,
							HanziLiteral: lit,
							Facet:        domain.CardFacet(hf),
							State:        domain.FSRSStateNew,
							DueAt:        now,
						})
						if err != nil {
							return 0, 0, err
						}
						if created {
							addedH = true
						}
					}
					if addedH {
						hanziCreated++
					}
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return hanziCreated, vocabCreated, nil
}

// ListUserCards lists cards for the Collection Explorer from SQLite.

// DeleteCard removes a user's FSRS card locally and queues deletion for Supabase sync.
func (s *Store) DeleteCard(ctx context.Context, userID, cardID string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	var hanziLit string
	err = tx.QueryRowContext(ctx, `
		SELECT hanzi_literal FROM cards WHERE id = ? AND user_id = ?
	`, cardID, userID).Scan(&hanziLit)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	if err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM cards WHERE id = ? AND user_id = ?`, cardID, userID); err != nil {
		return "", err
	}
	if err := enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "card",
		EntityID:   cardID,
		Op:         "delete",
		Payload:    map[string]any{"id": cardID, "user_id": userID},
	}); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return hanziLit, nil
}

func ensureHanziLocalTx(ctx context.Context, tx *sql.Tx, literal string, fallback *domain.Hanzi) error {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hanzi WHERE literal = ?`, literal).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	var trad, rad, decomp string
	var pinyins, meanings []string
	if fallback != nil {
		trad = fallback.Traditional
		rad = fallback.Radical
		decomp = fallback.Decomposition
		pinyins = fallback.PinyinReadings
		meanings = fallback.MeaningsEN
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO hanzi (literal, traditional, pinyin_readings, meanings_en, radical, decomposition)
		VALUES (?, ?, ?, ?, ?, ?)
	`, literal, trad, marshalJSONString(pinyins), marshalJSONString(meanings), rad, decomp); err != nil {
		return err
	}
	return enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "hanzi",
		EntityID:   literal,
		Op:         "ensure",
		Payload: map[string]any{
			"literal":         literal,
			"traditional":     trad,
			"pinyin_readings": pinyins,
			"meanings_en":     meanings,
			"radical":         rad,
			"decomposition":   decomp,
		},
	})
}

func insertSentenceLocalTx(
	ctx context.Context, tx *sql.Tx,
	userID, targetHanzi, targetVocabID,
	chineseText, targetWord, targetPoS, pinyinText, translation, sourceType, sourceTitle, sourceURL string,
) (string, error) {
	id := newUUID()
	st := string(domain.NormalizeSourceType(sourceType))
	nowStr := formatTimeUTC(time.Now().UTC())
	_, err := tx.ExecContext(ctx, `
		INSERT INTO sentences (
			id, user_id, target_hanzi, target_vocab_id, chinese_text,
			target_word_text, target_pos, pinyin_text, translation_text,
			source_type, source_title, source_url, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, userID, targetHanzi, targetVocabID, strings.TrimSpace(chineseText),
		strings.TrimSpace(targetWord), strings.TrimSpace(targetPoS), strings.TrimSpace(pinyinText), strings.TrimSpace(translation),
		st, strings.TrimSpace(sourceTitle), strings.TrimSpace(sourceURL), nowStr)
	if err != nil {
		return "", err
	}
	if err := enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "sentence",
		EntityID:   id,
		Op:         "upsert",
		Payload: map[string]any{
			"id":               id,
			"user_id":          userID,
			"target_hanzi":     targetHanzi,
			"target_vocab_id":  targetVocabID,
			"chinese_text":     strings.TrimSpace(chineseText),
			"target_word_text": strings.TrimSpace(targetWord),
			"target_pos":       strings.TrimSpace(targetPoS),
			"pinyin_text":      strings.TrimSpace(pinyinText),
			"translation_text": strings.TrimSpace(translation),
			"source_type":      st,
			"source_title":     strings.TrimSpace(sourceTitle),
			"source_url":       strings.TrimSpace(sourceURL),
			"created_at":       nowStr,
		},
	}); err != nil {
		return "", err
	}
	return id, nil
}

func needsSentenceForSubjectTx(ctx context.Context, tx *sql.Tx, userID string, subj domain.CardSubjectType, hanziLit, vocabID string, facets []string) bool {
	for _, f := range facets {
		var sentID string
		err := tx.QueryRowContext(ctx, `
			SELECT sentence_id FROM cards
			WHERE user_id = ? AND subject_type = ? AND hanzi_literal = ? AND vocab_id = ? AND facet = ?
			ORDER BY reps DESC, stability DESC, created_at ASC
			LIMIT 1
		`, userID, string(subj), hanziLit, vocabID, f).Scan(&sentID)
		if errors.Is(err, sql.ErrNoRows) || sentID == "" {
			return true
		}
	}
	return false
}

// ensureUniqueFacetCardLocalTx guarantees at most 1 card per (user_id, subject_type, hanzi_literal, vocab_id, facet),
// regardless of sentence_id. If a card already exists for that facet, it unsuspends/prioritizes it instead of duplicating.
func ensureUniqueFacetCardLocalTx(ctx context.Context, tx *sql.Tx, c domain.Card) (string, bool, error) {
	var existing domain.Card
	var dueStr, createdStr, updatedStr string
	var lastRev sql.NullString
	var suspInt, buriedInt int

	err := tx.QueryRowContext(ctx, `
		SELECT
			id, user_id, subject_type, hanzi_literal, vocab_id, sentence_id,
			facet, state, due_at, stability, difficulty,
			elapsed_days, scheduled_days, reps, lapses, learning_step,
			last_review_at, is_suspended, is_buried, created_at, updated_at
		FROM cards
		WHERE user_id = ? AND subject_type = ? AND hanzi_literal = ? AND vocab_id = ? AND facet = ?
		ORDER BY reps DESC, stability DESC, created_at ASC
		LIMIT 1
	`, c.UserID, string(c.SubjectType), c.HanziLiteral, c.VocabID, string(c.Facet)).Scan(
		&existing.ID, &existing.UserID, &existing.SubjectType, &existing.HanziLiteral, &existing.VocabID, &existing.SentenceID,
		&existing.Facet, &existing.State, &dueStr, &existing.Stability, &existing.Difficulty,
		&existing.ElapsedDays, &existing.ScheduledDays, &existing.Reps, &existing.Lapses, &existing.LearningStep,
		&lastRev, &suspInt, &buriedInt, &createdStr, &updatedStr,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return insertCardLocalTx(ctx, tx, c)
	}
	if err != nil {
		return "", false, err
	}

	existing.DueAt = parseTimeUTC(dueStr)
	existing.CreatedAt = parseTimeUTC(createdStr)
	existing.UpdatedAt = parseTimeUTC(updatedStr)
	if lastRev.Valid && lastRev.String != "" {
		t := parseTimeUTC(lastRev.String)
		existing.LastReviewAt = &t
	}
	existing.IsSuspended = suspInt != 0
	existing.IsBuried = buriedInt != 0

	changed := false
	if existing.IsSuspended || existing.IsBuried {
		existing.IsSuspended = false
		existing.IsBuried = false
		changed = true
	}
	if existing.State == domain.FSRSStateNew && existing.LearningStep == 0 && c.LearningStep > 0 {
		existing.LearningStep = c.LearningStep
		changed = true
	}
	if existing.SentenceID == "" && c.SentenceID != "" {
		existing.SentenceID = c.SentenceID
		changed = true
	}

	if changed {
		existing.UpdatedAt = time.Now().UTC()
		if _, err := tx.ExecContext(ctx, `
			UPDATE cards
			SET sentence_id = ?, learning_step = ?, is_suspended = 0, is_buried = 0, updated_at = ?
			WHERE id = ? AND user_id = ?
		`, existing.SentenceID, existing.LearningStep, formatTimeUTC(existing.UpdatedAt), existing.ID, existing.UserID); err != nil {
			return "", false, err
		}
		if err := enqueueOutboxTx(ctx, tx, outboxEvent{
			EntityType: "card",
			EntityID:   existing.ID,
			Op:         "upsert",
			Payload:    cardToSyncMap(existing),
		}); err != nil {
			return "", false, err
		}
	}

	return existing.ID, false, nil
}

func insertCardLocalTx(ctx context.Context, tx *sql.Tx, c domain.Card) (string, bool, error) {
	if c.ID == "" {
		c.ID = newUUID()
	}
	if c.State == "" {
		c.State = domain.FSRSStateNew
	}
	now := time.Now().UTC()
	if c.DueAt.IsZero() {
		c.DueAt = now
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now

	res, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO cards (
			id, user_id, subject_type, hanzi_literal, vocab_id, sentence_id,
			facet, state, due_at, stability, difficulty,
			elapsed_days, scheduled_days, reps, lapses, learning_step,
			last_review_at, is_suspended, is_buried, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, c.ID, c.UserID, string(c.SubjectType), c.HanziLiteral, c.VocabID, c.SentenceID,
		string(c.Facet), string(c.State), formatTimeUTC(c.DueAt), c.Stability, c.Difficulty,
		c.ElapsedDays, c.ScheduledDays, c.Reps, c.Lapses, c.LearningStep,
		formatTimePtrUTC(c.LastReviewAt), boolToInt(c.IsSuspended), boolToInt(c.IsBuried),
		formatTimeUTC(c.CreatedAt), formatTimeUTC(c.UpdatedAt))
	if err != nil {
		return "", false, fmt.Errorf("falha ao inserir card SQLite: %w", err)
	}
	aff, err := res.RowsAffected()
	if err != nil {
		return "", false, fmt.Errorf("falha ao verificar RowsAffected do card: %w", err)
	}
	if aff == 0 {
		var existingID string
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM cards
			WHERE user_id = ? AND subject_type = ? AND hanzi_literal = ?
			  AND vocab_id = ? AND facet = ? AND sentence_id = ?
			LIMIT 1
		`, c.UserID, string(c.SubjectType), c.HanziLiteral, c.VocabID, string(c.Facet), c.SentenceID).Scan(&existingID)
		return existingID, false, err
	}

	if err := enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "card",
		EntityID:   c.ID,
		Op:         "upsert",
		Payload:    cardToSyncMap(c),
	}); err != nil {
		return "", false, err
	}
	return c.ID, true, nil
}

func cardToSyncMap(c domain.Card) map[string]any {
	return map[string]any{
		"id":             c.ID,
		"user_id":        c.UserID,
		"subject_type":   string(c.SubjectType),
		"hanzi_literal":  c.HanziLiteral,
		"vocab_id":       c.VocabID,
		"sentence_id":    c.SentenceID,
		"facet":          string(c.Facet),
		"state":          string(c.State),
		"due_at":         formatTimeUTC(c.DueAt),
		"stability":      c.Stability,
		"difficulty":     c.Difficulty,
		"elapsed_days":   c.ElapsedDays,
		"scheduled_days": c.ScheduledDays,
		"reps":           c.Reps,
		"lapses":         c.Lapses,
		"learning_step":  c.LearningStep,
		"last_review_at": formatTimePtrUTC(c.LastReviewAt),
		"is_suspended":   c.IsSuspended,
		"is_buried":      c.IsBuried,
		"created_at":     formatTimeUTC(c.CreatedAt),
		"updated_at":     formatTimeUTC(c.UpdatedAt),
	}
}

func loadUserPrefsLocalTx(ctx context.Context, tx *sql.Tx, userID string) (hanziFacets []string, vocabFacets []string, enforceGate bool, err error) {
	enforceGate = true
	hanziFacets = []string{"meaning", "write"}
	vocabFacets = []string{"meaning", "audio"}
	if userID == "" {
		return hanziFacets, vocabFacets, enforceGate, nil
	}
	var hfJSON, vfJSON string
	var gateInt int
	err = tx.QueryRowContext(ctx, `
		SELECT enabled_hanzi_facets, enabled_vocab_facets, enforce_hanzi_first_gate
		FROM user_settings WHERE user_id = ?
	`, userID).Scan(&hfJSON, &vfJSON, &gateInt)
	if errors.Is(err, sql.ErrNoRows) {
		return hanziFacets, vocabFacets, true, nil
	}
	if err != nil {
		return nil, nil, true, err
	}
	if s := unmarshalStringSlice(hfJSON); len(s) > 0 {
		hanziFacets = s
	}
	if s := unmarshalStringSlice(vfJSON); len(s) > 0 {
		vocabFacets = s
	}
	return hanziFacets, vocabFacets, gateInt != 0, nil
}
