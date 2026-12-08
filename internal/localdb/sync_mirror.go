package localdb

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SyncStatus summarizes local SQLite <-> Supabase Cloud synchronization state.
type SyncStatus struct {
	Mode       string     `json:"mode"` // "local_first" | "postgres"
	Online     bool       `json:"online"`
	State      string     `json:"state"` // "synced" | "syncing" | "offline" | "error"
	Pending    int        `json:"pending"`
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
	LastError  string     `json:"last_error,omitempty"`
}

// LocalCatalogStats summarizes table counts in the local SQLite database.
type LocalCatalogStats struct {
	Hanzi           int64
	VocabItems      int64
	Radicals        int64
	Confusables     int64
	CorpusSentences int64
	Cards           int64
	PendingOutbox   int64
}

// GetLocalCatalogStats counts local SQLite tables for diagnostics and CLI output.
func (s *Store) GetLocalCatalogStats(ctx context.Context) (LocalCatalogStats, error) {
	var st LocalCatalogStats
	queries := []struct {
		q string
		d *int64
	}{
		{`SELECT COUNT(*) FROM hanzi`, &st.Hanzi},
		{`SELECT COUNT(*) FROM vocab_items`, &st.VocabItems},
		{`SELECT COUNT(*) FROM radicals`, &st.Radicals},
		{`SELECT COUNT(*) FROM hanzi_confusables`, &st.Confusables},
		{`SELECT COUNT(*) FROM corpus_sentences`, &st.CorpusSentences},
		{`SELECT COUNT(*) FROM cards`, &st.Cards},
		{`SELECT COUNT(*) FROM sync_outbox`, &st.PendingOutbox},
	}
	for _, item := range queries {
		if err := s.db.QueryRowContext(ctx, item.q).Scan(item.d); err != nil {
			return st, err
		}
	}
	return st, nil
}

// PullFullFromPostgres mirrors the full Supabase Cloud catalog and user SRS state into local SQLite.
func PullFullFromPostgres(ctx context.Context, store *Store, pool *pgxpool.Pool, userID string) error {
	if pool == nil {
		return fmt.Errorf("pool PostgreSQL nulo para espelhamento local")
	}

	// 1. Hanzi (with strokes_svg & etymology)
	if err := mirrorHanzi(ctx, store, pool); err != nil {
		return err
	}
	// 2. Vocab items, Vocab-Hanzi map & HSK syllabus
	if err := mirrorVocabAndSyllabus(ctx, store, pool); err != nil {
		return err
	}
	// 3. Radicals & Confusables
	if err := mirrorRadicalsAndConfusables(ctx, store, pool, userID); err != nil {
		return err
	}
	// 4. Tatoeba corpus_sentences + inverted index corpus_sentence_hanzi (batched per 5,000 rows)
	if err := mirrorCorpusSentences(ctx, store, pool); err != nil {
		return err
	}
	// 5. User data (user_settings, sentences, cards, review_logs)
	if userID != "" {
		if err := mirrorUserAll(ctx, store, pool, userID); err != nil {
			return err
		}
	}

	nowStr := formatTimeUTC(time.Now().UTC())
	if err := store.SetMeta(ctx, "catalog_synced_at", nowStr); err != nil {
		return err
	}
	if err := store.SetMeta(ctx, "user_last_pull_at", nowStr); err != nil {
		return err
	}
	if userID != "" {
		if err := store.SetMeta(ctx, "active_user_id", userID); err != nil {
			return err
		}
	}
	return nil
}

func mirrorHanzi(ctx context.Context, store *Store, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `
		SELECT
			literal, COALESCE(traditional, ''), pinyin_readings, zhuyin_readings,
			meanings_en, meanings_pt, pos_tags, COALESCE(radical, ''),
			COALESCE(stroke_count, 0), COALESCE(decomposition, ''),
			COALESCE(etymology::text, ''), COALESCE(strokes_svg::text, ''),
			COALESCE(audio_storage_key, ''), COALESCE(hsk_level_min, 0),
			COALESCE(frequency_rank, 0), is_standalone_word
		FROM public.hanzi
	`)
	if err != nil {
		return fmt.Errorf("falha ao ler hanzi do Supabase: %w", err)
	}
	defer rows.Close()

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO hanzi (
			literal, traditional, pinyin_readings, zhuyin_readings,
			meanings_en, meanings_pt, pos_tags, radical, stroke_count,
			decomposition, etymology, strokes_svg, audio_storage_key,
			hsk_level_min, frequency_rank, is_standalone_word
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(literal) DO UPDATE SET
			traditional        = excluded.traditional,
			pinyin_readings    = excluded.pinyin_readings,
			zhuyin_readings    = excluded.zhuyin_readings,
			meanings_en        = excluded.meanings_en,
			meanings_pt        = excluded.meanings_pt,
			pos_tags           = excluded.pos_tags,
			radical            = excluded.radical,
			stroke_count       = excluded.stroke_count,
			decomposition      = excluded.decomposition,
			etymology          = excluded.etymology,
			strokes_svg        = excluded.strokes_svg,
			audio_storage_key  = excluded.audio_storage_key,
			hsk_level_min      = excluded.hsk_level_min,
			frequency_rank     = excluded.frequency_rank,
			is_standalone_word = excluded.is_standalone_word
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for rows.Next() {
		var lit, trad, rad, decomp, ety, svg, audio string
		var pys, zhs, ens, pts, pos []string
		var stroke, hskMin, freq int
		var standalone bool
		if err := rows.Scan(
			&lit, &trad, &pys, &zhs, &ens, &pts, &pos, &rad,
			&stroke, &decomp, &ety, &svg, &audio, &hskMin, &freq, &standalone,
		); err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx,
			lit, trad, marshalJSONString(pys), marshalJSONString(zhs),
			marshalJSONString(ens), marshalJSONString(pts), marshalJSONString(pos),
			rad, stroke, decomp, ety, svg, audio, hskMin, freq, boolToInt(standalone),
		); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func mirrorVocabAndSyllabus(ctx context.Context, store *Store, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `
		SELECT
			id::text, simplified, traditional, pinyin, COALESCE(pinyin_numbered, ''),
			COALESCE(zhuyin, ''), pos_tags, meanings_en, meanings_pt,
			COALESCE(hsk_level_min, 0), hsk_levels,
			COALESCE(audio_storage_key, ''), COALESCE(audio_original_name, '')
		FROM public.vocab_items
	`)
	if err != nil {
		return fmt.Errorf("falha ao ler vocab_items do Supabase: %w", err)
	}
	defer rows.Close()

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO vocab_items (
			id, simplified, traditional, pinyin, pinyin_numbered, zhuyin,
			pos_tags, meanings_en, meanings_pt, hsk_level_min, hsk_levels,
			audio_storage_key, audio_original_name
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			simplified          = excluded.simplified,
			traditional         = excluded.traditional,
			pinyin              = excluded.pinyin,
			pinyin_numbered     = excluded.pinyin_numbered,
			zhuyin              = excluded.zhuyin,
			pos_tags            = excluded.pos_tags,
			meanings_en         = excluded.meanings_en,
			meanings_pt         = excluded.meanings_pt,
			hsk_level_min       = excluded.hsk_level_min,
			hsk_levels          = excluded.hsk_levels,
			audio_storage_key   = excluded.audio_storage_key,
			audio_original_name = excluded.audio_original_name
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for rows.Next() {
		var id, simp, trad, py, pyNum, zy, audioKey, audioOrig string
		var pos, ens, pts []string
		var hskMin int
		var hskLevels []int16
		if err := rows.Scan(
			&id, &simp, &trad, &py, &pyNum, &zy,
			&pos, &ens, &pts, &hskMin, &hskLevels, &audioKey, &audioOrig,
		); err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx,
			id, simp, trad, py, pyNum, zy,
			marshalJSONString(pos), marshalJSONString(ens), marshalJSONString(pts),
			hskMin, marshalJSONString(hskLevels), audioKey, audioOrig,
		); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	// vocab_hanzi_map
	mRows, err := pool.Query(ctx, `SELECT vocab_id::text, position, hanzi_char FROM public.vocab_hanzi_map`)
	if err != nil {
		return fmt.Errorf("falha ao ler vocab_hanzi_map do Supabase: %w", err)
	}
	defer mRows.Close()

	mtx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = mtx.Rollback() }()

	mStmt, err := mtx.PrepareContext(ctx, `
		INSERT OR IGNORE INTO vocab_hanzi_map (vocab_id, position, hanzi_char) VALUES (?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer mStmt.Close()

	for mRows.Next() {
		var vid, ch string
		var pos int
		if err := mRows.Scan(&vid, &pos, &ch); err != nil {
			return err
		}
		if _, err := mStmt.ExecContext(ctx, vid, pos, ch); err != nil {
			return err
		}
	}
	if err := mRows.Err(); err != nil {
		return err
	}
	if err := mtx.Commit(); err != nil {
		return err
	}

	// hsk_syllabus_entries
	sRows, err := pool.Query(ctx, `
		SELECT id, vocab_id::text, hsk_level, hsk_label, COALESCE(pos_raw, ''), deck_order, COALESCE(anki_note_id, 0)
		FROM public.hsk_syllabus_entries
	`)
	if err != nil {
		return fmt.Errorf("falha ao ler hsk_syllabus_entries do Supabase: %w", err)
	}
	defer sRows.Close()

	stx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = stx.Rollback() }()

	if _, err := stx.ExecContext(ctx, `DELETE FROM hsk_syllabus_entries`); err != nil {
		return err
	}
	sStmt, err := stx.PrepareContext(ctx, `
		INSERT INTO hsk_syllabus_entries (id, vocab_id, hsk_level, hsk_label, pos_raw, deck_order, anki_note_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer sStmt.Close()

	for sRows.Next() {
		var id, hskLvl, deckOrder int64
		var ankiNoteID int64
		var vid, hskLbl, posRaw string
		if err := sRows.Scan(&id, &vid, &hskLvl, &hskLbl, &posRaw, &deckOrder, &ankiNoteID); err != nil {
			return err
		}
		if _, err := sStmt.ExecContext(ctx, id, vid, hskLvl, hskLbl, posRaw, deckOrder, ankiNoteID); err != nil {
			return err
		}
	}
	if err := sRows.Err(); err != nil {
		return err
	}
	return stx.Commit()
}

func mirrorRadicalsAndConfusables(ctx context.Context, store *Store, pool *pgxpool.Pool, userID string) error {
	rRows, err := pool.Query(ctx, `
		SELECT radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt
		FROM public.radicals
	`)
	if err != nil {
		return fmt.Errorf("falha ao ler radicals do Supabase: %w", err)
	}
	defer rRows.Close()

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	rStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO radicals (radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(radical) DO UPDATE SET
			kangxi_number = excluded.kangxi_number,
			variants      = excluded.variants,
			stroke_count  = excluded.stroke_count,
			pinyin        = excluded.pinyin,
			name_pt       = excluded.name_pt,
			meaning_pt    = excluded.meaning_pt
	`)
	if err != nil {
		return err
	}
	defer rStmt.Close()

	for rRows.Next() {
		var rad, py, namePT, meanPT string
		var num, strokes int
		var vars []string
		if err := rRows.Scan(&rad, &num, &vars, &strokes, &py, &namePT, &meanPT); err != nil {
			return err
		}
		if _, err := rStmt.ExecContext(ctx, rad, num, marshalJSONString(vars), strokes, py, namePT, meanPT); err != nil {
			return err
		}
	}
	if err := rRows.Err(); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	// hanzi_confusables
	cRows, err := pool.Query(ctx, `
		SELECT id::text, COALESCE(user_id::text, ''), hanzi_a, hanzi_b, kind, COALESCE(note_pt, ''), created_at
		FROM public.hanzi_confusables
		WHERE user_id IS NULL OR ($1 <> '' AND user_id = $1::uuid)
	`, userID)
	if err != nil {
		return fmt.Errorf("falha ao ler hanzi_confusables do Supabase: %w", err)
	}
	defer cRows.Close()

	ctxTx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = ctxTx.Rollback() }()

	cStmt, err := ctxTx.PrepareContext(ctx, `
		INSERT INTO hanzi_confusables (id, user_id, hanzi_a, hanzi_b, kind, note_pt, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, hanzi_a, hanzi_b) DO UPDATE SET
			kind    = excluded.kind,
			note_pt = excluded.note_pt
	`)
	if err != nil {
		return err
	}
	defer cStmt.Close()

	for cRows.Next() {
		var id, uid, a, b, kind, note string
		var createdAt time.Time
		if err := cRows.Scan(&id, &uid, &a, &b, &kind, &note, &createdAt); err != nil {
			return err
		}
		if _, err := cStmt.ExecContext(ctx, id, uid, a, b, kind, note, formatTimeUTC(createdAt)); err != nil {
			return err
		}
	}
	if err := cRows.Err(); err != nil {
		return err
	}
	return ctxTx.Commit()
}

type corpusRow struct {
	id      int64
	zh      string
	py      string
	pt      string
	en      string
	chars   []string
	charLen int
	hskMax  int
}

func mirrorCorpusSentences(ctx context.Context, store *Store, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `
		SELECT
			tatoeba_id, chinese_text, pinyin_text,
			COALESCE(translation_pt, ''), COALESCE(translation_en, ''),
			hanzi_chars, char_len, COALESCE(hsk_max_level, 0)
		FROM public.corpus_sentences
	`)
	if err != nil {
		return fmt.Errorf("falha ao ler corpus_sentences do Supabase: %w", err)
	}
	defer rows.Close()

	if _, err := store.db.ExecContext(ctx, `DELETE FROM corpus_sentence_hanzi`); err != nil {
		return err
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM corpus_sentences`); err != nil {
		return err
	}

	const batchSize = 5000
	batch := make([]corpusRow, 0, batchSize)

	flush := func(items []corpusRow) error {
		if len(items) == 0 {
			return nil
		}
		tx, err := store.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()

		cStmt, err := tx.PrepareContext(ctx, `
			INSERT INTO corpus_sentences (
				tatoeba_id, chinese_text, pinyin_text, translation_pt,
				translation_en, hanzi_chars, char_len, hsk_max_level
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`)
		if err != nil {
			return err
		}
		defer cStmt.Close()

		idxStmt, err := tx.PrepareContext(ctx, `
			INSERT OR IGNORE INTO corpus_sentence_hanzi (hanzi_char, tatoeba_id) VALUES (?, ?)
		`)
		if err != nil {
			return err
		}
		defer idxStmt.Close()

		for _, it := range items {
			if _, err := cStmt.ExecContext(ctx,
				it.id, it.zh, it.py, it.pt, it.en, marshalJSONString(it.chars), it.charLen, it.hskMax,
			); err != nil {
				return err
			}
			for _, ch := range it.chars {
				if ch == "" {
					continue
				}
				if _, err := idxStmt.ExecContext(ctx, ch, it.id); err != nil {
					return err
				}
			}
		}
		return tx.Commit()
	}

	for rows.Next() {
		var it corpusRow
		if err := rows.Scan(&it.id, &it.zh, &it.py, &it.pt, &it.en, &it.chars, &it.charLen, &it.hskMax); err != nil {
			return err
		}
		batch = append(batch, it)
		if len(batch) >= batchSize {
			if err := flush(batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return flush(batch)
}

func mirrorUserAll(ctx context.Context, store *Store, pool *pgxpool.Pool, userID string) error {
	return pullUserSince(ctx, store, pool, userID, time.Time{})
}

func pullUserSince(ctx context.Context, store *Store, pool *pgxpool.Pool, userID string, since time.Time) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	pendingOutbox := make(map[string]struct{})
	oRows, err := tx.QueryContext(ctx, `SELECT entity_type, entity_id FROM sync_outbox`)
	if err != nil {
		return err
	}
	for oRows.Next() {
		var et, eid string
		if err := oRows.Scan(&et, &eid); err == nil {
			pendingOutbox[et+":"+eid] = struct{}{}
		}
	}
	oRows.Close()

	hasSince := !since.IsZero()

	// 1. user_settings
	if _, pending := pendingOutbox["user_settings:"+userID]; !pending {
		var dnh, dnv, drl int
		var gate, showTrad, showZy bool
		var minStab, ret float64
		var weights []float64
		var hf, vf []string
		var upd time.Time
		err := pool.QueryRow(ctx, `
			SELECT
				daily_new_hanzi_limit, daily_new_vocab_limit, daily_review_limit,
				enforce_hanzi_first_gate, hanzi_unlock_min_stability, desired_retention::float8,
				fsrs_weights, enabled_hanzi_facets::text[], enabled_vocab_facets::text[],
				show_traditional, show_zhuyin, updated_at
			FROM public.user_settings
			WHERE user_id = $1::uuid AND ($2 = false OR updated_at >= $3)
		`, userID, hasSince, since).Scan(
			&dnh, &dnv, &drl, &gate, &minStab, &ret,
			&weights, &hf, &vf, &showTrad, &showZy, &upd,
		)
		if err == nil {
			if _, err := tx.ExecContext(ctx, `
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
				WHERE user_settings.updated_at < excluded.updated_at OR user_settings.updated_at = ''
			`, userID, dnh, dnv, drl, boolToInt(gate), minStab, ret,
				marshalJSONString(weights), marshalJSONString(hf), marshalJSONString(vf),
				boolToInt(showTrad), boolToInt(showZy), formatTimeUTC(upd)); err != nil {
				return err
			}
		}
	}

	// 2. sentences
	sRows, err := pool.Query(ctx, `
		SELECT
			id::text, COALESCE(user_id::text, ''), COALESCE(target_hanzi, ''),
			COALESCE(target_vocab_id::text, ''), chinese_text,
			COALESCE(target_word_text, ''), COALESCE(target_pos, ''),
			COALESCE(pinyin_text, ''), COALESCE(translation_text, ''),
			source_type::text, COALESCE(source_title, ''), COALESCE(source_url, ''),
			created_at
		FROM public.sentences
		WHERE user_id = $1::uuid AND ($2 = false OR created_at >= $3)
	`, userID, hasSince, since)
	if err != nil {
		return err
	}
	for sRows.Next() {
		var id, uid, th, tv, zh, tw, tpos, py, tr, stype, stitle, surl string
		var cat time.Time
		if err := sRows.Scan(&id, &uid, &th, &tv, &zh, &tw, &tpos, &py, &tr, &stype, &stitle, &surl, &cat); err != nil {
			sRows.Close()
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO sentences (
				id, user_id, target_hanzi, target_vocab_id, chinese_text,
				target_word_text, target_pos, pinyin_text, translation_text,
				source_type, source_title, source_url, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, id, uid, th, tv, zh, tw, tpos, py, tr, stype, stitle, surl, formatTimeUTC(cat)); err != nil {
			sRows.Close()
			return err
		}
	}
	sRows.Close()

	// 3. cards
	cRows, err := pool.Query(ctx, `
		SELECT
			id::text, user_id::text, subject_type::text,
			COALESCE(hanzi_literal, ''), COALESCE(vocab_id::text, ''), COALESCE(sentence_id::text, ''),
			facet::text, state::text, due_at, stability, difficulty,
			elapsed_days, scheduled_days, reps, lapses, learning_step,
			last_review_at, is_suspended, is_buried, created_at, updated_at
		FROM public.cards
		WHERE user_id = $1::uuid AND ($2 = false OR updated_at >= $3)
	`, userID, hasSince, since)
	if err != nil {
		return err
	}
	for cRows.Next() {
		var id, uid, subj, lit, vid, sid, facet, state string
		var due, cat, upd time.Time
		var lastRev *time.Time
		var stab, diff float64
		var elap, schedDays, reps, lapses, step int
		var susp, buried bool
		if err := cRows.Scan(
			&id, &uid, &subj, &lit, &vid, &sid, &facet, &state, &due, &stab, &diff,
			&elap, &schedDays, &reps, &lapses, &step, &lastRev, &susp, &buried, &cat, &upd,
		); err != nil {
			cRows.Close()
			return err
		}
		if _, pending := pendingOutbox["card:"+id]; pending {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cards (
				id, user_id, subject_type, hanzi_literal, vocab_id, sentence_id,
				facet, state, due_at, stability, difficulty,
				elapsed_days, scheduled_days, reps, lapses, learning_step,
				last_review_at, is_suspended, is_buried, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				state          = excluded.state,
				due_at         = excluded.due_at,
				stability      = excluded.stability,
				difficulty     = excluded.difficulty,
				elapsed_days   = excluded.elapsed_days,
				scheduled_days = excluded.scheduled_days,
				reps           = excluded.reps,
				lapses         = excluded.lapses,
				learning_step  = excluded.learning_step,
				last_review_at = excluded.last_review_at,
				is_suspended   = excluded.is_suspended,
				is_buried      = excluded.is_buried,
				updated_at     = excluded.updated_at
			WHERE cards.updated_at < excluded.updated_at
		`, id, uid, subj, lit, vid, sid, facet, state, formatTimeUTC(due), stab, diff,
			elap, schedDays, reps, lapses, step, formatTimePtrUTC(lastRev),
			boolToInt(susp), boolToInt(buried), formatTimeUTC(cat), formatTimeUTC(upd)); err != nil {
			cRows.Close()
			return err
		}
	}
	cRows.Close()

	// 4. review_logs (append-only)
	lRows, err := pool.Query(ctx, `
		SELECT
			id::text, card_id::text, user_id::text, rating, state_before::text,
			stability_before, difficulty_before, elapsed_days, scheduled_days,
			review_duration_ms, reviewed_at
		FROM public.review_logs
		WHERE user_id = $1::uuid AND ($2 = false OR reviewed_at >= $3)
	`, userID, hasSince, since)
	if err != nil {
		return err
	}
	for lRows.Next() {
		var id, cid, uid, stateBefore string
		var rating, elap, schedDays, dur int
		var stabB, diffB float64
		var revAt time.Time
		if err := lRows.Scan(&id, &cid, &uid, &rating, &stateBefore, &stabB, &diffB, &elap, &schedDays, &dur, &revAt); err != nil {
			lRows.Close()
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO review_logs (
				id, card_id, user_id, rating, state_before,
				stability_before, difficulty_before, elapsed_days, scheduled_days,
				review_duration_ms, reviewed_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, id, cid, uid, rating, stateBefore, stabB, diffB, elap, schedDays, dur, formatTimeUTC(revAt)); err != nil {
			lRows.Close()
			return err
		}
	}
	lRows.Close()

	return tx.Commit()
}

func nonNilStrs(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
