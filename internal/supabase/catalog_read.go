package supabase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

// RelatedWord summarizes a compound word containing a given Hanzi.
type RelatedWord struct {
	VocabID     string                `json:"vocab_id"`
	Simplified  string                `json:"simplified"`
	Traditional string                `json:"traditional"`
	Pinyin      string                `json:"pinyin"`
	Syllables   []dictionary.SyllableTone `json:"syllables"`
	PoS         []dictionary.PoSTag   `json:"pos"`
	MeaningsEN  []string              `json:"meanings_en"`
	HSKLevelMin int16                 `json:"hsk_level_min,omitempty"`
	AudioURL    string                `json:"audio_url,omitempty"`
}

// HanziDetail returns full character metadata (including SVG strokes and etymology) and HSK compound words.
type HanziDetail struct {
	Literal          string            `json:"literal"`
	Traditional      string            `json:"traditional,omitempty"`
	PinyinReadings   []string          `json:"pinyin_readings"`
	ZhuyinReadings   []string          `json:"zhuyin_readings,omitempty"`
	MeaningsEN       []string          `json:"meanings_en"`
	MeaningsPT       []string          `json:"meanings_pt,omitempty"`
	PoS              []dictionary.PoSTag `json:"pos,omitempty"`
	Radical          string            `json:"radical,omitempty"`
	StrokeCount      int16             `json:"stroke_count,omitempty"`
	Decomposition    string            `json:"decomposition,omitempty"`
	Etymology        json.RawMessage   `json:"etymology,omitempty"`
	StrokesSVG       json.RawMessage   `json:"strokes_svg,omitempty"`
	AudioURL         string            `json:"audio_url,omitempty"`
	HSKLevelMin      int16             `json:"hsk_level_min,omitempty"`
	IsStandaloneWord bool              `json:"is_standalone_word"`
	CardStatus       string            `json:"card_status"`
	CardID           string            `json:"card_id,omitempty"`
	RelatedWords     []RelatedWord     `json:"related_words"`
}

// LoadEngineData loads lightweight lexical catalogs for the in-memory Trie engine.
// When localCedictPath exists on disk, CC-CEDICT is parsed locally for fast startup.
func LoadEngineData(ctx context.Context, pool *pgxpool.Pool, localCedictPath string) ([]domain.Hanzi, []domain.VocabItem, []domain.CedictEntry, error) {
	hanziList, err := loadHanziLight(ctx, pool)
	if err != nil {
		return nil, nil, nil, err
	}

	vocabList, err := loadVocabLight(ctx, pool)
	if err != nil {
		return nil, nil, nil, err
	}

	var cedictList []domain.CedictEntry
	if localCedictPath != "" {
		if f, openErr := os.Open(localCedictPath); openErr == nil {
			cedictList, err = dictionary.ParseCedict(f)
			_ = f.Close()
			if err != nil {
				return nil, nil, nil, fmt.Errorf("falha ao ler CC-CEDICT local %s: %w", localCedictPath, err)
			}
		}
	}
	if cedictList == nil {
		cedictList, err = loadCedictFromDB(ctx, pool)
		if err != nil {
			return nil, nil, nil, err
		}
	}

	return hanziList, vocabList, cedictList, nil
}

func loadHanziLight(ctx context.Context, pool *pgxpool.Pool) ([]domain.Hanzi, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			literal,
			COALESCE(traditional, ''),
			pinyin_readings,
			zhuyin_readings,
			meanings_en,
			meanings_pt,
			pos_tags,
			COALESCE(radical, ''),
			COALESCE(stroke_count, 0),
			COALESCE(decomposition, ''),
			COALESCE(audio_storage_key, ''),
			COALESCE(hsk_level_min, 0),
			COALESCE(frequency_rank, 0),
			is_standalone_word
		FROM public.hanzi
	`)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar hanzi do PostgreSQL: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Hanzi, 0, 10000)
	for rows.Next() {
		var h domain.Hanzi
		if err := rows.Scan(
			&h.Literal,
			&h.Traditional,
			&h.PinyinReadings,
			&h.ZhuyinReadings,
			&h.MeaningsEN,
			&h.MeaningsPT,
			&h.PoSTags,
			&h.Radical,
			&h.StrokeCount,
			&h.Decomposition,
			&h.AudioStorageKey,
			&h.HSKLevelMin,
			&h.FrequencyRank,
			&h.IsStandaloneWord,
		); err != nil {
			return nil, fmt.Errorf("falha ao ler linha hanzi: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro durante leitura de hanzi: %w", err)
	}
	return out, nil
}

func loadVocabLight(ctx context.Context, pool *pgxpool.Pool) ([]domain.VocabItem, error) {
	rows, err := pool.Query(ctx, `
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
			hsk_levels,
			COALESCE(audio_storage_key, ''),
			COALESCE(audio_original_name, '')
		FROM public.vocab_items
	`)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar vocab_items do PostgreSQL: %w", err)
	}
	defer rows.Close()

	out := make([]domain.VocabItem, 0, 12000)
	for rows.Next() {
		var v domain.VocabItem
		if err := rows.Scan(
			&v.ID,
			&v.Simplified,
			&v.Traditional,
			&v.Pinyin,
			&v.PinyinNumbered,
			&v.Zhuyin,
			&v.PoSTags,
			&v.MeaningsEN,
			&v.MeaningsPT,
			&v.HSKLevelMin,
			&v.HSKLevels,
			&v.AudioStorageKey,
			&v.AudioOriginalName,
		); err != nil {
			return nil, fmt.Errorf("falha ao ler linha vocab_items: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro durante leitura de vocab_items: %w", err)
	}
	return out, nil
}

func loadCedictFromDB(ctx context.Context, pool *pgxpool.Pool) ([]domain.CedictEntry, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			id,
			simplified,
			traditional,
			pinyin_numbered,
			pinyin_marks,
			pos_tags,
			definitions,
			classifiers,
			COALESCE(variant_of, '')
		FROM public.cedict_entries
	`)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar cedict_entries do PostgreSQL: %w", err)
	}
	defer rows.Close()

	out := make([]domain.CedictEntry, 0, 130000)
	for rows.Next() {
		var c domain.CedictEntry
		if err := rows.Scan(
			&c.ID,
			&c.Simplified,
			&c.Traditional,
			&c.PinyinNumbered,
			&c.PinyinMarks,
			&c.PoSTags,
			&c.Definitions,
			&c.Classifiers,
			&c.VariantOf,
		); err != nil {
			return nil, fmt.Errorf("falha ao ler linha cedict_entries: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro durante leitura de cedict_entries: %w", err)
	}
	return out, nil
}

// GetHanziDetail loads full character details (including SVG strokes, etymology, card status, and HSK words).
func GetHanziDetail(ctx context.Context, pool *pgxpool.Pool, userID, literal string) (HanziDetail, error) {
	var detail HanziDetail
	var posCodes []string
	var audioKey string
	var etyBytes, svgBytes []byte

	err := pool.QueryRow(ctx, `
		SELECT
			literal,
			COALESCE(traditional, ''),
			pinyin_readings,
			zhuyin_readings,
			meanings_en,
			meanings_pt,
			pos_tags,
			COALESCE(radical, ''),
			COALESCE(stroke_count, 0),
			COALESCE(decomposition, ''),
			etymology,
			strokes_svg,
			COALESCE(audio_storage_key, ''),
			COALESCE(hsk_level_min, 0),
			is_standalone_word
		FROM public.hanzi
		WHERE literal = $1
	`, literal).Scan(
		&detail.Literal,
		&detail.Traditional,
		&detail.PinyinReadings,
		&detail.ZhuyinReadings,
		&detail.MeaningsEN,
		&detail.MeaningsPT,
		&posCodes,
		&detail.Radical,
		&detail.StrokeCount,
		&detail.Decomposition,
		&etyBytes,
		&svgBytes,
		&audioKey,
		&detail.HSKLevelMin,
		&detail.IsStandaloneWord,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return detail, domain.ErrNotFound
		}
		return detail, fmt.Errorf("falha ao consultar detalhe do hanzi %s: %w", literal, err)
	}

	detail.PoS = dictionary.DescribePoS(posCodes)
	detail.AudioURL = dictionary.AudioURLFromKey(audioKey)
	if len(etyBytes) > 0 {
		detail.Etymology = json.RawMessage(etyBytes)
	}
	if len(svgBytes) > 0 {
		detail.StrokesSVG = json.RawMessage(svgBytes)
	}

	detail.CardStatus = "none"
	if userID != "" {
		var cID, cState string
		err := pool.QueryRow(ctx, `
			SELECT id::text, state::text
			FROM public.cards
			WHERE user_id = $1::uuid AND subject_type = 'hanzi' AND hanzi_literal = $2
			ORDER BY stability DESC, reps DESC
			LIMIT 1
		`, userID, literal).Scan(&cID, &cState)
		if err == nil {
			detail.CardID = cID
			detail.CardStatus = cState
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return detail, fmt.Errorf("falha ao consultar card do hanzi %s: %w", literal, err)
		}
	}

	wRows, err := pool.Query(ctx, `
		SELECT
			sub.id,
			sub.simplified,
			sub.traditional,
			sub.pinyin,
			sub.pinyin_numbered,
			sub.pos_tags,
			sub.meanings_en,
			sub.hsk_min,
			sub.audio_key
		FROM (
			SELECT DISTINCT ON (v.id)
				v.id::text AS id,
				v.simplified,
				v.traditional,
				v.pinyin,
				COALESCE(v.pinyin_numbered, '') AS pinyin_numbered,
				v.pos_tags,
				v.meanings_en,
				COALESCE(v.hsk_level_min, 0) AS hsk_min,
				COALESCE(v.audio_storage_key, '') AS audio_key
			FROM public.vocab_hanzi_map m
			JOIN public.vocab_items v ON v.id = m.vocab_id
			WHERE m.hanzi_char = $1
			ORDER BY v.id
		) sub
		ORDER BY CASE WHEN sub.hsk_min = 0 THEN 99 ELSE sub.hsk_min END ASC,
		         char_length(sub.simplified) ASC,
		         sub.simplified ASC
		LIMIT 12
	`, literal)
	if err != nil {
		return detail, fmt.Errorf("falha ao consultar palavras relacionadas para %s: %w", literal, err)
	}
	defer wRows.Close()

	detail.RelatedWords = make([]RelatedWord, 0, 12)
	for wRows.Next() {
		var rw RelatedWord
		var pNum, wAudio string
		var wPoS []string
		if err := wRows.Scan(
			&rw.VocabID,
			&rw.Simplified,
			&rw.Traditional,
			&rw.Pinyin,
			&pNum,
			&wPoS,
			&rw.MeaningsEN,
			&rw.HSKLevelMin,
			&wAudio,
		); err != nil {
			return detail, fmt.Errorf("falha ao ler palavra relacionada de %s: %w", literal, err)
		}
		rw.Syllables = dictionary.SplitSyllablesWithTones(rw.Pinyin, pNum)
		rw.PoS = dictionary.DescribePoS(wPoS)
		rw.AudioURL = dictionary.AudioURLFromKey(wAudio)
		detail.RelatedWords = append(detail.RelatedWords, rw)
	}
	if err := wRows.Err(); err != nil {
		return detail, fmt.Errorf("erro durante leitura de palavras relacionadas para %s: %w", literal, err)
	}

	return detail, nil
}
