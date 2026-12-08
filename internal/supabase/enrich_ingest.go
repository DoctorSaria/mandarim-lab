package supabase

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
)

// UpsertRadicals bulk-upserts all 214 Kangxi radicals into public.radicals.
func UpsertRadicals(ctx context.Context, pool *pgxpool.Pool, radicals []dictionary.RadicalEntry) (int, error) {
	if len(radicals) == 0 {
		return 0, nil
	}
	rows := make([][]any, 0, len(radicals))
	for _, r := range radicals {
		rows = append(rows, []any{
			r.Radical,
			r.KangxiNumber,
			nonNilTextSlice(r.Variants),
			r.StrokeCount,
			r.Pinyin,
			r.NamePT,
			r.MeaningPT,
		})
	}

	err := copyAndMerge(ctx, pool, `
		CREATE TEMP TABLE tmp_radicals (
			radical       TEXT,
			kangxi_number SMALLINT,
			variants      TEXT[],
			stroke_count  SMALLINT,
			pinyin        TEXT,
			name_pt       TEXT,
			meaning_pt    TEXT
		) ON COMMIT DROP;
	`, "tmp_radicals", []string{
		"radical", "kangxi_number", "variants", "stroke_count", "pinyin", "name_pt", "meaning_pt",
	}, rows, `
		INSERT INTO public.radicals (
			radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt
		)
		SELECT
			radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt
		FROM tmp_radicals
		ON CONFLICT (radical) DO UPDATE SET
			kangxi_number = EXCLUDED.kangxi_number,
			variants      = EXCLUDED.variants,
			stroke_count  = EXCLUDED.stroke_count,
			pinyin        = EXCLUDED.pinyin,
			name_pt       = EXCLUDED.name_pt,
			meaning_pt    = EXCLUDED.meaning_pt;
	`)
	if err != nil {
		return 0, fmt.Errorf("falha ao gravar radicals: %w", err)
	}
	return len(rows), nil
}

// UpsertCuratedConfusables inserts symmetric global confusable pairs (user_id IS NULL)
// filtering to characters present in public.hanzi.
func UpsertCuratedConfusables(ctx context.Context, pool *pgxpool.Pool, pairs []dictionary.ConfusablePair) (int, error) {
	if len(pairs) == 0 {
		return 0, nil
	}

	type pairKey struct{ a, b string }
	seen := make(map[pairKey]struct{}, len(pairs)*2)
	rows := make([][]any, 0, len(pairs)*2)

	addDir := func(a, b, kind, note string) {
		if a == "" || b == "" || a == b {
			return
		}
		k := pairKey{a: a, b: b}
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		if kind == "" {
			kind = "visual"
		}
		rows = append(rows, []any{a, b, kind, nullIfEmpty(note)})
	}

	for _, p := range pairs {
		addDir(p.A, p.B, p.Kind, p.NotePT)
		addDir(p.B, p.A, p.Kind, p.NotePT)
	}

	err := copyAndMerge(ctx, pool, `
		CREATE TEMP TABLE tmp_confusables (
			hanzi_a TEXT,
			hanzi_b TEXT,
			kind    TEXT,
			note_pt TEXT
		) ON COMMIT DROP;
	`, "tmp_confusables", []string{"hanzi_a", "hanzi_b", "kind", "note_pt"}, rows, `
		INSERT INTO public.hanzi_confusables (user_id, hanzi_a, hanzi_b, kind, note_pt)
		SELECT NULL::uuid, t.hanzi_a, t.hanzi_b, t.kind, t.note_pt
		FROM tmp_confusables t
		WHERE EXISTS (SELECT 1 FROM public.hanzi h1 WHERE h1.literal = t.hanzi_a)
		  AND EXISTS (SELECT 1 FROM public.hanzi h2 WHERE h2.literal = t.hanzi_b)
		ON CONFLICT (user_id, hanzi_a, hanzi_b) DO UPDATE SET
			kind    = EXCLUDED.kind,
			note_pt = EXCLUDED.note_pt;
	`)
	if err != nil {
		return 0, fmt.Errorf("falha ao gravar hanzi_confusables: %w", err)
	}
	return len(rows), nil
}

// UpsertCorpusSentences bulk-upserts Tatoeba sentences in batches of 5000 via COPY.
func UpsertCorpusSentences(ctx context.Context, pool *pgxpool.Pool, sentences []dictionary.CorpusSentence) (int, error) {
	if len(sentences) == 0 {
		return 0, nil
	}

	const batchSize = 5000
	for start := 0; start < len(sentences); start += batchSize {
		end := start + batchSize
		if end > len(sentences) {
			end = len(sentences)
		}
		batch := sentences[start:end]
		rows := make([][]any, 0, len(batch))
		for _, s := range batch {
			var hskMax any
			if s.HSKMaxLevel >= 1 && s.HSKMaxLevel <= 7 {
				hskMax = s.HSKMaxLevel
			}
			rows = append(rows, []any{
				s.TatoebaID,
				s.ChineseText,
				s.PinyinText,
				nullIfEmpty(s.TranslationPT),
				nullIfEmpty(s.TranslationEN),
				nonNilTextSlice(s.HanziChars),
				s.CharLen,
				hskMax,
			})
		}

		err := copyAndMerge(ctx, pool, `
			CREATE TEMP TABLE tmp_corpus (
				tatoeba_id     BIGINT,
				chinese_text   TEXT,
				pinyin_text    TEXT,
				translation_pt TEXT,
				translation_en TEXT,
				hanzi_chars    TEXT[],
				char_len       SMALLINT,
				hsk_max_level  SMALLINT
			) ON COMMIT DROP;
		`, "tmp_corpus", []string{
			"tatoeba_id", "chinese_text", "pinyin_text", "translation_pt",
			"translation_en", "hanzi_chars", "char_len", "hsk_max_level",
		}, rows, `
			INSERT INTO public.corpus_sentences (
				tatoeba_id, chinese_text, pinyin_text, translation_pt,
				translation_en, hanzi_chars, char_len, hsk_max_level
			)
			SELECT
				tatoeba_id, chinese_text, pinyin_text, translation_pt,
				translation_en, hanzi_chars, char_len, hsk_max_level
			FROM tmp_corpus
			ON CONFLICT (tatoeba_id) DO UPDATE SET
				chinese_text   = EXCLUDED.chinese_text,
				pinyin_text    = EXCLUDED.pinyin_text,
				translation_pt = COALESCE(EXCLUDED.translation_pt, public.corpus_sentences.translation_pt),
				translation_en = COALESCE(EXCLUDED.translation_en, public.corpus_sentences.translation_en),
				hanzi_chars    = EXCLUDED.hanzi_chars,
				char_len       = EXCLUDED.char_len,
				hsk_max_level  = EXCLUDED.hsk_max_level;
		`)
		if err != nil {
			return start, fmt.Errorf("falha no lote corpus_sentences [%d:%d]: %w", start, end, err)
		}
	}

	return len(sentences), nil
}
