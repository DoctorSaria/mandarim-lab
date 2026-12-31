package supabase

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// CatalogStats holds row counts of the catalog and user tables in PostgreSQL.
type CatalogStats struct {
	HanziTotal        int64
	HanziWithStrokes  int64
	HanziWithHSK      int64
	VocabItems        int64
	VocabHanziMap     int64
	HSKSyllabus       int64
	CedictEntries     int64
	Radicals          int64
	Confusables       int64
	CorpusSentences   int64
	CorpusWithPT      int64
	UserSettings      int64
	Cards             int64
}

type vocabKey struct {
	simplified  string
	traditional string
	pinyin      string
}

// UpsertHanzi bulk-upserts Hanzi characters in batches of 1000 via COPY + temp table.
func UpsertHanzi(ctx context.Context, pool *pgxpool.Pool, items []domain.Hanzi) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}

	// Deduplicate by Literal preserving last/merged item
	seen := make(map[string]domain.Hanzi, len(items))
	deduped := make([]domain.Hanzi, 0, len(items))
	for _, h := range items {
		if h.Literal == "" {
			continue
		}
		if _, exists := seen[h.Literal]; !exists {
			deduped = append(deduped, h)
		}
		seen[h.Literal] = h
	}
	for i := range deduped {
		deduped[i] = seen[deduped[i].Literal]
	}

	const batchSize = 1000
	for start := 0; start < len(deduped); start += batchSize {
		end := start + batchSize
		if end > len(deduped) {
			end = len(deduped)
		}
		if err := upsertHanziBatch(ctx, pool, deduped[start:end]); err != nil {
			return start, fmt.Errorf("falha no lote hanzi [%d:%d]: %w", start, end, err)
		}
	}
	return len(deduped), nil
}

func upsertHanziBatch(ctx context.Context, pool *pgxpool.Pool, batch []domain.Hanzi) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire conn: %w", err)
	}
	defer conn.Release()

	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	_, err = tx.Exec(ctx, `
		CREATE TEMP TABLE tmp_hanzi (
			literal            TEXT,
			traditional        TEXT,
			pinyin_readings    TEXT[],
			zhuyin_readings    TEXT[],
			meanings_en        TEXT[],
			meanings_pt        TEXT[],
			pos_tags           TEXT[],
			radical            TEXT,
			stroke_count       SMALLINT,
			decomposition      TEXT,
			etymology          TEXT,
			strokes_svg        TEXT,
			audio_storage_key  TEXT,
			hsk_level_min      SMALLINT,
			frequency_rank     INTEGER,
			is_standalone_word BOOLEAN
		) ON COMMIT DROP;
	`)
	if err != nil {
		return fmt.Errorf("create tmp_hanzi: %w", err)
	}

	rows := make([][]any, 0, len(batch))
	for _, h := range batch {
		var strokeCount any
		if h.StrokeCount > 0 {
			strokeCount = h.StrokeCount
		}
		var hskMin any
		if h.HSKLevelMin >= 1 && h.HSKLevelMin <= 7 {
			hskMin = h.HSKLevelMin
		}
		var freqRank any
		if h.FrequencyRank > 0 {
			freqRank = h.FrequencyRank
		}
		rows = append(rows, []any{
			h.Literal,
			nullIfEmpty(h.Traditional),
			nonNilTextSlice(h.PinyinReadings),
			nonNilTextSlice(h.ZhuyinReadings),
			nonNilTextSlice(h.MeaningsEN),
			nonNilTextSlice(h.MeaningsPT),
			nonNilTextSlice(h.PoSTags),
			nullIfEmpty(h.Radical),
			strokeCount,
			nullIfEmpty(h.Decomposition),
			nullIfEmpty(strings.TrimSpace(string(h.Etymology))),
			nullIfEmpty(strings.TrimSpace(string(h.StrokesSVG))),
			nullIfEmpty(h.AudioStorageKey),
			hskMin,
			freqRank,
			h.IsStandaloneWord,
		})
	}

	cols := []string{
		"literal", "traditional", "pinyin_readings", "zhuyin_readings",
		"meanings_en", "meanings_pt", "pos_tags", "radical",
		"stroke_count", "decomposition", "etymology", "strokes_svg",
		"audio_storage_key", "hsk_level_min", "frequency_rank", "is_standalone_word",
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"tmp_hanzi"}, cols, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("copy tmp_hanzi: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO public.hanzi (
			literal, traditional, pinyin_readings, zhuyin_readings,
			meanings_en, meanings_pt, pos_tags, radical,
			stroke_count, decomposition, etymology, strokes_svg,
			audio_storage_key, hsk_level_min, frequency_rank, is_standalone_word
		)
		SELECT
			literal, traditional, pinyin_readings, zhuyin_readings,
			meanings_en, meanings_pt, pos_tags, radical,
			stroke_count, decomposition, etymology::jsonb, strokes_svg::jsonb,
			audio_storage_key, hsk_level_min, frequency_rank, is_standalone_word
		FROM tmp_hanzi
		ON CONFLICT (literal) DO UPDATE SET
			traditional        = COALESCE(NULLIF(EXCLUDED.traditional, ''), public.hanzi.traditional),
			pinyin_readings    = CASE WHEN cardinality(EXCLUDED.pinyin_readings) > 0 THEN EXCLUDED.pinyin_readings ELSE public.hanzi.pinyin_readings END,
			zhuyin_readings    = CASE WHEN cardinality(EXCLUDED.zhuyin_readings) > 0 THEN EXCLUDED.zhuyin_readings ELSE public.hanzi.zhuyin_readings END,
			meanings_en        = CASE WHEN cardinality(EXCLUDED.meanings_en) > 0 THEN EXCLUDED.meanings_en ELSE public.hanzi.meanings_en END,
			pos_tags           = CASE WHEN cardinality(EXCLUDED.pos_tags) > 0 THEN EXCLUDED.pos_tags ELSE public.hanzi.pos_tags END,
			radical            = COALESCE(NULLIF(EXCLUDED.radical, ''), public.hanzi.radical),
			stroke_count       = COALESCE(EXCLUDED.stroke_count, public.hanzi.stroke_count),
			decomposition      = COALESCE(NULLIF(EXCLUDED.decomposition, ''), public.hanzi.decomposition),
			etymology          = COALESCE(EXCLUDED.etymology, public.hanzi.etymology),
			strokes_svg        = COALESCE(EXCLUDED.strokes_svg, public.hanzi.strokes_svg),
			audio_storage_key  = COALESCE(NULLIF(EXCLUDED.audio_storage_key, ''), public.hanzi.audio_storage_key),
			hsk_level_min      = LEAST(public.hanzi.hsk_level_min, EXCLUDED.hsk_level_min),
			frequency_rank     = COALESCE(EXCLUDED.frequency_rank, public.hanzi.frequency_rank),
			is_standalone_word = public.hanzi.is_standalone_word OR EXCLUDED.is_standalone_word,
			updated_at         = now();
	`)
	if err != nil {
		return fmt.Errorf("upsert hanzi: %w", err)
	}

	return tx.Commit(ctx)
}

// UpdateHanziFrequencyRanks bulk-updates public.hanzi.frequency_rank using unnest arrays.
func UpdateHanziFrequencyRanks(ctx context.Context, pool *pgxpool.Pool, ranks map[string]int) (int64, error) {
	if len(ranks) == 0 {
		return 0, nil
	}
	lits := make([]string, 0, len(ranks))
	vals := make([]int32, 0, len(ranks))
	for lit, rank := range ranks {
		if rank <= 0 || lit == "" {
			continue
		}
		lits = append(lits, lit)
		vals = append(vals, int32(rank))
	}
	tag, err := pool.Exec(ctx, `
		UPDATE public.hanzi AS h
		SET frequency_rank = u.rank_val,
		    updated_at     = now()
		FROM unnest($1::text[], $2::int[]) AS u(literal, rank_val)
		WHERE h.literal = u.literal
	`, lits, vals)
	if err != nil {
		return 0, fmt.Errorf("atualizar frequency_rank no Postgres: %w", err)
	}
	return tag.RowsAffected(), nil
}

// UpsertVocabAndSyllabus bulk-upserts vocab_items, vocab_hanzi_map, and hsk_syllabus_entries.
func UpsertVocabAndSyllabus(ctx context.Context, pool *pgxpool.Pool, vocabs []domain.VocabItem, syllabus []domain.HSKSyllabusEntry) (int, int, int, error) {
	if len(vocabs) == 0 {
		return 0, 0, 0, nil
	}

	const batchSize = 5000
	for start := 0; start < len(vocabs); start += batchSize {
		end := start + batchSize
		if end > len(vocabs) {
			end = len(vocabs)
		}
		if err := upsertVocabBatch(ctx, pool, vocabs[start:end]); err != nil {
			return 0, 0, 0, fmt.Errorf("falha no lote vocab_items [%d:%d]: %w", start, end, err)
		}
	}

	// Fetch UUID map for all vocab_items
	idByKey := make(map[vocabKey]string, len(vocabs))
	qRows, err := pool.Query(ctx, `SELECT id::text, simplified, traditional, pinyin FROM public.vocab_items`)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("falha ao carregar IDs de vocab_items: %w", err)
	}
	for qRows.Next() {
		var id, simp, trad, pin string
		if err := qRows.Scan(&id, &simp, &trad, &pin); err != nil {
			qRows.Close()
			return 0, 0, 0, fmt.Errorf("falha ao ler vocab_items ID: %w", err)
		}
		idByKey[vocabKey{simplified: simp, traditional: trad, pinyin: pin}] = id
	}
	if err := qRows.Err(); err != nil {
		qRows.Close()
		return 0, 0, 0, fmt.Errorf("erro durante leitura de vocab_items IDs: %w", err)
	}
	qRows.Close()

	// Build vocab_hanzi_map rows
	type vhmRow struct {
		vocabID   string
		pos       int16
		hanziChar string
	}
	vhmRows := make([]vhmRow, 0, len(vocabs)*2)
	for _, v := range vocabs {
		vid, ok := idByKey[vocabKey{simplified: v.Simplified, traditional: v.Traditional, pinyin: v.Pinyin}]
		if !ok {
			continue
		}
		runes := domain.ExtractHanziRunes(v.Simplified)
		for idx, r := range runes {
			vhmRows = append(vhmRows, vhmRow{
				vocabID:   vid,
				pos:       int16(idx),
				hanziChar: string(r),
			})
		}
	}

	for start := 0; start < len(vhmRows); start += 10000 {
		end := start + 10000
		if end > len(vhmRows) {
			end = len(vhmRows)
		}
		slice := vhmRows[start:end]
		copyRows := make([][]any, 0, len(slice))
		for _, r := range slice {
			copyRows = append(copyRows, []any{r.vocabID, r.pos, r.hanziChar})
		}
		if err := copyAndMerge(ctx, pool, `
			CREATE TEMP TABLE tmp_vhm (
				vocab_id   TEXT,
				position   SMALLINT,
				hanzi_char TEXT
			) ON COMMIT DROP;
		`, "tmp_vhm", []string{"vocab_id", "position", "hanzi_char"}, copyRows, `
			INSERT INTO public.vocab_hanzi_map (vocab_id, position, hanzi_char)
			SELECT vocab_id::uuid, position, hanzi_char
			FROM tmp_vhm
			ON CONFLICT (vocab_id, position) DO UPDATE SET
				hanzi_char = EXCLUDED.hanzi_char;
		`); err != nil {
			return 0, 0, 0, fmt.Errorf("falha ao inserir vocab_hanzi_map: %w", err)
		}
	}

	// Build hsk_syllabus_entries rows (deduplicating safely by (vocab_id, hsk_level, pos_raw))
	type hskKey struct {
		vocabID  string
		hskLevel int16
		posRaw   string
	}
	hskSeen := make(map[hskKey]struct{}, len(syllabus))
	hskCopyRows := make([][]any, 0, len(syllabus))
	for _, s := range syllabus {
		vid, ok := idByKey[vocabKey{simplified: s.Simplified, traditional: s.Traditional, pinyin: s.Pinyin}]
		if !ok {
			continue
		}
		k := hskKey{vocabID: vid, hskLevel: s.HSKLevel, posRaw: s.PoSRaw}
		if _, dup := hskSeen[k]; dup {
			continue
		}
		hskSeen[k] = struct{}{}
		hskCopyRows = append(hskCopyRows, []any{
			vid,
			s.HSKLevel,
			s.HSKLabel,
			s.PoSRaw,
			s.DeckOrder,
			s.AnkiNoteID,
		})
	}

	if len(hskCopyRows) > 0 {
		if err := copyAndMerge(ctx, pool, `
			CREATE TEMP TABLE tmp_hsk (
				vocab_id     TEXT,
				hsk_level    SMALLINT,
				hsk_label    TEXT,
				pos_raw      TEXT,
				deck_order   INTEGER,
				anki_note_id BIGINT
			) ON COMMIT DROP;
		`, "tmp_hsk", []string{"vocab_id", "hsk_level", "hsk_label", "pos_raw", "deck_order", "anki_note_id"}, hskCopyRows, `
			INSERT INTO public.hsk_syllabus_entries (vocab_id, hsk_level, hsk_label, pos_raw, deck_order, anki_note_id)
			SELECT vocab_id::uuid, hsk_level, hsk_label, pos_raw, deck_order, anki_note_id
			FROM tmp_hsk
			ON CONFLICT (vocab_id, hsk_level, pos_raw) DO UPDATE SET
				hsk_label    = EXCLUDED.hsk_label,
				deck_order   = EXCLUDED.deck_order,
				anki_note_id = EXCLUDED.anki_note_id;
		`); err != nil {
			return 0, 0, 0, fmt.Errorf("falha ao inserir hsk_syllabus_entries: %w", err)
		}
	}

	return len(vocabs), len(vhmRows), len(hskCopyRows), nil
}

func upsertVocabBatch(ctx context.Context, pool *pgxpool.Pool, batch []domain.VocabItem) error {
	rows := make([][]any, 0, len(batch))
	for _, v := range batch {
		var hskMin any
		if v.HSKLevelMin >= 1 && v.HSKLevelMin <= 7 {
			hskMin = v.HSKLevelMin
		}
		hskLevels := v.HSKLevels
		if hskLevels == nil {
			hskLevels = []int16{}
		}
		rows = append(rows, []any{
			v.Simplified,
			v.Traditional,
			v.Pinyin,
			nullIfEmpty(v.PinyinNumbered),
			nullIfEmpty(v.Zhuyin),
			nonNilTextSlice(v.PoSTags),
			nonNilTextSlice(v.MeaningsEN),
			nonNilTextSlice(v.MeaningsPT),
			nullIfEmpty(v.MeaningRawHTML),
			hskMin,
			hskLevels,
			nullIfEmpty(v.AudioStorageKey),
			nullIfEmpty(v.AudioOriginalName),
			nullIfEmpty(v.AnkiGUID),
		})
	}

	return copyAndMerge(ctx, pool, `
		CREATE TEMP TABLE tmp_vocab (
			simplified          TEXT,
			traditional         TEXT,
			pinyin              TEXT,
			pinyin_numbered     TEXT,
			zhuyin              TEXT,
			pos_tags            TEXT[],
			meanings_en         TEXT[],
			meanings_pt         TEXT[],
			meaning_raw_html    TEXT,
			hsk_level_min       SMALLINT,
			hsk_levels          SMALLINT[],
			audio_storage_key   TEXT,
			audio_original_name TEXT,
			anki_guid           TEXT
		) ON COMMIT DROP;
	`, "tmp_vocab", []string{
		"simplified", "traditional", "pinyin", "pinyin_numbered", "zhuyin",
		"pos_tags", "meanings_en", "meanings_pt", "meaning_raw_html",
		"hsk_level_min", "hsk_levels", "audio_storage_key", "audio_original_name", "anki_guid",
	}, rows, `
		INSERT INTO public.vocab_items (
			simplified, traditional, pinyin, pinyin_numbered, zhuyin,
			pos_tags, meanings_en, meanings_pt, meaning_raw_html,
			hsk_level_min, hsk_levels, audio_storage_key, audio_original_name, anki_guid
		)
		SELECT
			simplified, traditional, pinyin, pinyin_numbered, zhuyin,
			pos_tags, meanings_en, meanings_pt, meaning_raw_html,
			hsk_level_min, hsk_levels, audio_storage_key, audio_original_name, anki_guid
		FROM tmp_vocab
		ON CONFLICT (simplified, traditional, pinyin) DO UPDATE SET
			pinyin_numbered     = COALESCE(NULLIF(EXCLUDED.pinyin_numbered, ''), public.vocab_items.pinyin_numbered),
			zhuyin              = COALESCE(NULLIF(EXCLUDED.zhuyin, ''), public.vocab_items.zhuyin),
			pos_tags            = EXCLUDED.pos_tags,
			meanings_en         = EXCLUDED.meanings_en,
			meaning_raw_html    = COALESCE(NULLIF(EXCLUDED.meaning_raw_html, ''), public.vocab_items.meaning_raw_html),
			hsk_level_min       = LEAST(public.vocab_items.hsk_level_min, EXCLUDED.hsk_level_min),
			hsk_levels          = EXCLUDED.hsk_levels,
			audio_storage_key   = COALESCE(NULLIF(EXCLUDED.audio_storage_key, ''), public.vocab_items.audio_storage_key),
			audio_original_name = COALESCE(NULLIF(EXCLUDED.audio_original_name, ''), public.vocab_items.audio_original_name),
			anki_guid           = COALESCE(NULLIF(EXCLUDED.anki_guid, ''), public.vocab_items.anki_guid),
			updated_at          = now();
	`)
}

// UpsertCedict bulk-upserts CC-CEDICT entries in batches of 10000 via COPY + temp table.
func UpsertCedict(ctx context.Context, pool *pgxpool.Pool, entries []domain.CedictEntry) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}

	const batchSize = 10000
	for start := 0; start < len(entries); start += batchSize {
		end := start + batchSize
		if end > len(entries) {
			end = len(entries)
		}
		batch := entries[start:end]
		rows := make([][]any, 0, len(batch))
		for _, e := range batch {
			rows = append(rows, []any{
				e.Simplified,
				e.Traditional,
				e.PinyinNumbered,
				e.PinyinMarks,
				nonNilTextSlice(e.PoSTags),
				nonNilTextSlice(e.Definitions),
				nonNilTextSlice(e.Classifiers),
				nullIfEmpty(e.VariantOf),
				nullIfEmpty(e.RawLine),
			})
		}

		err := copyAndMerge(ctx, pool, `
			CREATE TEMP TABLE tmp_cedict (
				simplified      TEXT,
				traditional     TEXT,
				pinyin_numbered TEXT,
				pinyin_marks    TEXT,
				pos_tags        TEXT[],
				definitions     TEXT[],
				classifiers     TEXT[],
				variant_of      TEXT,
				raw_line        TEXT
			) ON COMMIT DROP;
		`, "tmp_cedict", []string{
			"simplified", "traditional", "pinyin_numbered", "pinyin_marks",
			"pos_tags", "definitions", "classifiers", "variant_of", "raw_line",
		}, rows, `
			INSERT INTO public.cedict_entries (
				simplified, traditional, pinyin_numbered, pinyin_marks,
				pos_tags, definitions, classifiers, variant_of, raw_line
			)
			SELECT
				simplified, traditional, pinyin_numbered, pinyin_marks,
				pos_tags, definitions, classifiers, variant_of, raw_line
			FROM tmp_cedict
			ON CONFLICT (simplified, traditional, pinyin_numbered) DO UPDATE SET
				pinyin_marks = EXCLUDED.pinyin_marks,
				pos_tags     = EXCLUDED.pos_tags,
				definitions  = EXCLUDED.definitions,
				classifiers  = EXCLUDED.classifiers,
				variant_of   = EXCLUDED.variant_of,
				raw_line     = EXCLUDED.raw_line;
		`)
		if err != nil {
			return start, fmt.Errorf("falha no lote cedict [%d:%d]: %w", start, end, err)
		}
	}
	return len(entries), nil
}

// GetCatalogStats queries current row counts across the catalog and user study tables.
func GetCatalogStats(ctx context.Context, pool *pgxpool.Pool) (CatalogStats, error) {
	var s CatalogStats
	err := pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM public.hanzi),
			(SELECT count(*) FROM public.hanzi WHERE strokes_svg IS NOT NULL),
			(SELECT count(*) FROM public.hanzi WHERE hsk_level_min IS NOT NULL),
			(SELECT count(*) FROM public.vocab_items),
			(SELECT count(*) FROM public.vocab_hanzi_map),
			(SELECT count(*) FROM public.hsk_syllabus_entries),
			(SELECT count(*) FROM public.cedict_entries),
			(SELECT count(*) FROM public.user_settings),
			(SELECT count(*) FROM public.cards)
	`).Scan(
		&s.HanziTotal,
		&s.HanziWithStrokes,
		&s.HanziWithHSK,
		&s.VocabItems,
		&s.VocabHanziMap,
		&s.HSKSyllabus,
		&s.CedictEntries,
		&s.UserSettings,
		&s.Cards,
	)
	if err != nil {
		return s, fmt.Errorf("falha ao consultar estatísticas do catálogo: %w", err)
	}

	// Optional 0002 enrichment counts (safe even before 0002 migration runs)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.radicals`).Scan(&s.Radicals)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.hanzi_confusables`).Scan(&s.Confusables)
	_ = pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE translation_pt IS NOT NULL)
		FROM public.corpus_sentences
	`).Scan(&s.CorpusSentences, &s.CorpusWithPT)

	return s, nil
}

func copyAndMerge(ctx context.Context, pool *pgxpool.Pool, createTempSQL, tempName string, cols []string, rows [][]any, mergeSQL string) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire conn: %w", err)
	}
	defer conn.Release()

	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, createTempSQL); err != nil {
		return fmt.Errorf("create %s: %w", tempName, err)
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{tempName}, cols, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("copy %s: %w", tempName, err)
	}
	if _, err := tx.Exec(ctx, mergeSQL); err != nil {
		return fmt.Errorf("merge %s: %w", tempName, err)
	}

	return tx.Commit(ctx)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nonNilTextSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
