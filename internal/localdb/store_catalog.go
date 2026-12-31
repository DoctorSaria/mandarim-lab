package localdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

type outboxEvent struct {
	EntityType string
	EntityID   string
	Op         string
	Payload    any
}

func enqueueOutboxTx(ctx context.Context, tx *sql.Tx, ev outboxEvent) error {
	payloadJSON := "{}"
	if ev.Payload != nil {
		b, err := json.Marshal(ev.Payload)
		if err != nil {
			return fmt.Errorf("falha ao serializar outbox %s/%s: %w", ev.EntityType, ev.Op, err)
		}
		payloadJSON = string(b)
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO sync_outbox (entity_type, entity_id, op, payload_json, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, ev.EntityType, ev.EntityID, ev.Op, payloadJSON, formatTimeUTC(time.Now().UTC()))
	if err != nil {
		return fmt.Errorf("falha ao enfileirar sync_outbox (%s/%s): %w", ev.EntityType, ev.Op, err)
	}
	return nil
}

// HasCatalog reports whether the local SQLite database already contains the lexical catalog.
func (s *Store) HasCatalog(ctx context.Context) (bool, error) {
	var hCnt, vCnt int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hanzi`).Scan(&hCnt); err != nil {
		return false, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM vocab_items`).Scan(&vCnt); err != nil {
		return false, err
	}
	return hCnt > 0 && vCnt > 0, nil
}

// GetMeta retrieves a string value from sync_meta.
func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM sync_meta WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

// SetMeta saves or updates a key in sync_meta.
func (s *Store) SetMeta(ctx context.Context, key, val string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sync_meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, val)
	return err
}

// PendingSyncCount returns how many local mutations are waiting in sync_outbox.
func (s *Store) PendingSyncCount(ctx context.Context) (int, error) {
	var cnt int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sync_outbox`).Scan(&cnt)
	return cnt, err
}

// LoadEngineData loads Hanzi and Vocab from local SQLite and CC-CEDICT from local disk for 100% offline startup.
func (s *Store) LoadEngineData(ctx context.Context, localCedictPath string) ([]domain.Hanzi, []domain.VocabItem, []domain.CedictEntry, error) {
	hanziList, err := s.loadHanziLight(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	vocabList, err := s.loadVocabLight(ctx)
	if err != nil {
		return nil, nil, nil, err
	}

	var cedictList []domain.CedictEntry
	if localCedictPath != "" {
		if f, openErr := os.Open(localCedictPath); openErr == nil {
			cedictList, err = dictionary.ParseCedict(f)
			if cerr := f.Close(); cerr != nil {
				log.Printf("[localdb] falha ao fechar %s: %v", localCedictPath, cerr)
			}
			if err != nil {
				return nil, nil, nil, fmt.Errorf("falha ao ler CC-CEDICT local %s: %w", localCedictPath, err)
			}
		}
	}
	return hanziList, vocabList, cedictList, nil
}

func (s *Store) loadHanziLight(ctx context.Context) ([]domain.Hanzi, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			literal, traditional, pinyin_readings, zhuyin_readings,
			meanings_en, meanings_pt, pos_tags, radical,
			stroke_count, decomposition, audio_storage_key,
			hsk_level_min, frequency_rank, is_standalone_word
		FROM hanzi
	`)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar hanzi do SQLite: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Hanzi, 0, 10000)
	for rows.Next() {
		var h domain.Hanzi
		var pyJSON, zhJSON, enJSON, ptJSON, posJSON string
		var stroke, hskMin, standalone int
		if err := rows.Scan(
			&h.Literal, &h.Traditional, &pyJSON, &zhJSON,
			&enJSON, &ptJSON, &posJSON, &h.Radical,
			&stroke, &h.Decomposition, &h.AudioStorageKey,
			&hskMin, &h.FrequencyRank, &standalone,
		); err != nil {
			return nil, err
		}
		h.PinyinReadings = unmarshalStringSlice(pyJSON)
		h.ZhuyinReadings = unmarshalStringSlice(zhJSON)
		h.MeaningsEN = unmarshalStringSlice(enJSON)
		h.MeaningsPT = unmarshalStringSlice(ptJSON)
		h.PoSTags = unmarshalStringSlice(posJSON)
		h.StrokeCount = int16(stroke)
		h.HSKLevelMin = int16(hskMin)
		h.IsStandaloneWord = standalone != 0
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) loadVocabLight(ctx context.Context) ([]domain.VocabItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			id, simplified, traditional, pinyin, pinyin_numbered, zhuyin,
			pos_tags, meanings_en, meanings_pt, hsk_level_min, hsk_levels,
			audio_storage_key, audio_original_name
		FROM vocab_items
	`)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar vocab_items do SQLite: %w", err)
	}
	defer rows.Close()

	out := make([]domain.VocabItem, 0, 12000)
	for rows.Next() {
		var v domain.VocabItem
		var posJSON, enJSON, ptJSON, hskLevelsJSON string
		var hskMin int
		if err := rows.Scan(
			&v.ID, &v.Simplified, &v.Traditional, &v.Pinyin, &v.PinyinNumbered, &v.Zhuyin,
			&posJSON, &enJSON, &ptJSON, &hskMin, &hskLevelsJSON,
			&v.AudioStorageKey, &v.AudioOriginalName,
		); err != nil {
			return nil, err
		}
		v.PoSTags = unmarshalStringSlice(posJSON)
		v.MeaningsEN = unmarshalStringSlice(enJSON)
		v.MeaningsPT = unmarshalStringSlice(ptJSON)
		v.HSKLevelMin = int16(hskMin)
		v.HSKLevels = unmarshalInt16Slice(hskLevelsJSON)
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetUserSettings loads per-user FSRS and Hanzi-First preferences from SQLite.

// GetHanziDetail loads full character metadata (including SVG strokes, card status, and HSK compound words).
func (s *Store) GetHanziDetail(ctx context.Context, userID, literal string) (supabase.HanziDetail, error) {
	var detail supabase.HanziDetail
	var pyJSON, zhJSON, enJSON, ptJSON, posJSON, etyStr, svgStr, audioKey string
	var standalone int

	err := s.db.QueryRowContext(ctx, `
		SELECT
			literal, traditional, pinyin_readings, zhuyin_readings,
			meanings_en, meanings_pt, pos_tags, radical, stroke_count,
			decomposition, etymology, strokes_svg, audio_storage_key,
			hsk_level_min, is_standalone_word
		FROM hanzi
		WHERE literal = ?
	`, literal).Scan(
		&detail.Literal, &detail.Traditional, &pyJSON, &zhJSON,
		&enJSON, &ptJSON, &posJSON, &detail.Radical, &detail.StrokeCount,
		&detail.Decomposition, &etyStr, &svgStr, &audioKey,
		&detail.HSKLevelMin, &standalone,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return detail, domain.ErrNotFound
	}
	if err != nil {
		return detail, fmt.Errorf("falha ao consultar hanzi %s no SQLite: %w", literal, err)
	}

	detail.PinyinReadings = unmarshalStringSlice(pyJSON)
	detail.ZhuyinReadings = unmarshalStringSlice(zhJSON)
	detail.MeaningsEN = unmarshalStringSlice(enJSON)
	detail.MeaningsPT = unmarshalStringSlice(ptJSON)
	detail.PoS = dictionary.DescribePoS(unmarshalStringSlice(posJSON))
	detail.AudioURL = dictionary.AudioURLFromKey(audioKey)
	detail.IsStandaloneWord = standalone != 0
	if etyStr != "" {
		detail.Etymology = json.RawMessage(etyStr)
	}
	if svgStr != "" {
		detail.StrokesSVG = json.RawMessage(svgStr)
	}

	detail.CardStatus = "none"
	if userID != "" {
		var cID, cState string
		err := s.db.QueryRowContext(ctx, `
			SELECT id, state FROM cards
			WHERE user_id = ? AND subject_type = 'hanzi' AND hanzi_literal = ?
			ORDER BY stability DESC, reps DESC
			LIMIT 1
		`, userID, literal).Scan(&cID, &cState)
		if err == nil {
			detail.CardID = cID
			detail.CardStatus = cState
		} else if !errors.Is(err, sql.ErrNoRows) {
			return detail, err
		}
	}

	wRows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT
			v.id, v.simplified, v.traditional, v.pinyin, v.pinyin_numbered,
			v.pos_tags, v.meanings_en, v.hsk_level_min, v.audio_storage_key
		FROM vocab_hanzi_map m
		JOIN vocab_items v ON v.id = m.vocab_id
		WHERE m.hanzi_char = ?
		ORDER BY CASE WHEN v.hsk_level_min = 0 THEN 99 ELSE v.hsk_level_min END ASC,
		         length(v.simplified) ASC,
		         v.simplified ASC
		LIMIT 12
	`, literal)
	if err != nil {
		return detail, fmt.Errorf("falha ao consultar palavras relacionadas para %s: %w", literal, err)
	}
	defer wRows.Close()

	detail.RelatedWords = make([]supabase.RelatedWord, 0, 12)
	for wRows.Next() {
		var rw supabase.RelatedWord
		var pNum, wPoSJSON, wENJSON, wAudio string
		if err := wRows.Scan(
			&rw.VocabID, &rw.Simplified, &rw.Traditional, &rw.Pinyin, &pNum,
			&wPoSJSON, &wENJSON, &rw.HSKLevelMin, &wAudio,
		); err != nil {
			return detail, err
		}
		rw.Syllables = dictionary.SplitSyllablesWithTones(rw.Pinyin, pNum)
		rw.PoS = dictionary.DescribePoS(unmarshalStringSlice(wPoSJSON))
		rw.MeaningsEN = unmarshalStringSlice(wENJSON)
		rw.AudioURL = dictionary.AudioURLFromKey(wAudio)
		detail.RelatedWords = append(detail.RelatedWords, rw)
	}
	return detail, wRows.Err()
}

// LoadUserKnownSnapshot builds the RAM snapshot of known Hanzi & Vocab cards for fast 3-layer analysis.
func (s *Store) LoadUserKnownSnapshot(ctx context.Context, userID string) (*dictionary.UserKnownSnapshot, error) {
	cfg, err := s.GetUserSettings(ctx, userID)
	if err != nil {
		return nil, err
	}
	snap := &dictionary.UserKnownSnapshot{
		Hanzi:                 make(map[string]dictionary.CardSummary),
		VocabBySimplified:     make(map[string]dictionary.CardSummary),
		VocabByID:             make(map[string]dictionary.CardSummary),
		EnforceHanziFirstGate: cfg.EnforceHanziFirstGate,
		HanziUnlockMinStab:    cfg.HanziUnlockMinStab,
	}
	if userID == "" {
		return snap, nil
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT
			c.id, c.subject_type, c.hanzi_literal, c.vocab_id,
			COALESCE(v.simplified, ''), c.state, c.reps, c.lapses, c.stability
		FROM cards c
		LEFT JOIN vocab_items v ON v.id = c.vocab_id
		WHERE c.user_id = ? AND c.is_suspended = 0
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar cards SQLite: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var cardID, subjType, hanziLit, vocabID, simplified, stateStr string
		var reps, lapses int32
		var stab float64
		if err := rows.Scan(&cardID, &subjType, &hanziLit, &vocabID, &simplified, &stateStr, &reps, &lapses, &stab); err != nil {
			return nil, err
		}
		sum := dictionary.CardSummary{
			CardID:    cardID,
			State:     domain.FSRSState(stateStr),
			Reps:      reps,
			Lapses:    lapses,
			Stability: stab,
		}
		switch domain.CardSubjectType(subjType) {
		case domain.CardSubjectHanzi:
			if hanziLit != "" {
				mergeCardSum(snap.Hanzi, hanziLit, sum)
			}
		case domain.CardSubjectVocab:
			if vocabID != "" {
				mergeCardSum(snap.VocabByID, vocabID, sum)
			}
			if simplified != "" {
				mergeCardSum(snap.VocabBySimplified, simplified, sum)
			}
		}
	}
	return snap, rows.Err()
}

func mergeCardSum(dst map[string]dictionary.CardSummary, key string, cand dictionary.CardSummary) {
	cur, ok := dst[key]
	if !ok {
		dst[key] = cand
		return
	}
	maxLapses := cur.Lapses
	if cand.Lapses > maxLapses {
		maxLapses = cand.Lapses
	}
	winner := cur
	if cand.Stability > cur.Stability || (cand.Stability == cur.Stability && cand.Reps > cur.Reps) {
		winner = cand
	}
	winner.Lapses = maxLapses
	dst[key] = winner
}

// UpdateHanziFrequencyRanks bulk-updates hanzi.frequency_rank inside a single SQLite transaction.
func (s *Store) UpdateHanziFrequencyRanks(ctx context.Context, ranks map[string]int) (int, error) {
	if len(ranks) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("iniciar tx frequency_rank sqlite: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `UPDATE hanzi SET frequency_rank = ? WHERE literal = ?`)
	if err != nil {
		return 0, fmt.Errorf("preparar update frequency_rank sqlite: %w", err)
	}
	defer stmt.Close()

	updated := 0
	for lit, rank := range ranks {
		if rank <= 0 || lit == "" {
			continue
		}
		res, err := stmt.ExecContext(ctx, rank, lit)
		if err != nil {
			return 0, fmt.Errorf("atualizar frequency_rank de %q: %w", lit, err)
		}
		if n, err := res.RowsAffected(); err == nil {
			updated += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit frequency_rank sqlite: %w", err)
	}
	return updated, nil
}
