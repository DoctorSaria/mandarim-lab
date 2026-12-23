package supabase

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
)

// ExampleSentence represents a Tatoeba sentence ranked by i+1 comprehensibility for the user.
type ExampleSentence struct {
	TatoebaID     int64  `json:"tatoeba_id"`
	ExampleID     string `json:"example_id,omitempty"`
	Source        string `json:"source,omitempty"`
	ChineseText   string `json:"chinese_text"`
	PinyinText    string `json:"pinyin_text"`
	TranslationPT string `json:"translation_pt,omitempty"`
	TranslationEN string `json:"translation_en,omitempty"`
	KnownPercent  int    `json:"known_percent"`
	IsIPlusOne    bool   `json:"is_i_plus_one"`
	HSKMaxLevel   int16  `json:"hsk_max_level,omitempty"`
}

// RadicalSummary combines a Kangxi radical with the user's SRS progress on its Hanzi.
type RadicalSummary struct {
	Radical       string   `json:"radical"`
	KangxiNumber  int16    `json:"kangxi_number"`
	Variants      []string `json:"variants"`
	StrokeCount   int16    `json:"stroke_count"`
	Pinyin        string   `json:"pinyin"`
	NamePT        string   `json:"name_pt"`
	MeaningPT     string   `json:"meaning_pt"`
	TotalHanzi    int      `json:"total_hanzi"`
	HSKHanzi      int      `json:"hsk_hanzi"`
	UnlockedHanzi int      `json:"unlocked_hanzi"`
	ReadyHanzi    int      `json:"ready_hanzi"`
}

// RadicalHanziItem summarizes a single character inside a Kangxi radical family.
type RadicalHanziItem struct {
	Literal     string `json:"literal"`
	Pinyin      string `json:"pinyin"`
	Meaning     string `json:"meaning"`
	StrokeCount int16  `json:"stroke_count"`
	HSKLevelMin int16  `json:"hsk_level_min"`
	CardStatus  string `json:"card_status"`
}

// RadicalDetail holds a Kangxi radical and its member Hanzi ordered by HSK level.
type RadicalDetail struct {
	Summary   RadicalSummary     `json:"summary"`
	HanziList []RadicalHanziItem `json:"hanzi_list"`
}

// LoadConfusablesMap loads global and user-logged confusable pairs keyed by hanzi_a.
func LoadConfusablesMap(ctx context.Context, pool *pgxpool.Pool, userID string) (map[string][]dictionary.ConfusableHint, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			c.hanzi_a,
			c.hanzi_b,
			COALESCE(hb.pinyin_readings[1], ''),
			COALESCE(hb.meanings_en[1], ''),
			COALESCE(hb.radical, ''),
			c.kind,
			COALESCE(c.note_pt, ''),
			(c.user_id IS NOT NULL) AS is_user
		FROM public.hanzi_confusables c
		JOIN public.hanzi hb ON hb.literal = c.hanzi_b
		WHERE c.user_id IS NULL
		   OR ($1 <> '' AND c.user_id = $1::uuid)
		ORDER BY (c.user_id IS NOT NULL) DESC, c.hanzi_b ASC
	`, userID)
	if err != nil {
		// Gracefully tolerate pre-0002 schema during boot if migration hasn't run yet
		if strings.Contains(err.Error(), "hanzi_confusables") {
			return nil, nil
		}
		return nil, fmt.Errorf("falha ao carregar hanzi_confusables: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]dictionary.ConfusableHint, 256)
	seen := make(map[string]struct{})
	for rows.Next() {
		var a string
		var hint dictionary.ConfusableHint
		if err := rows.Scan(
			&a, &hint.Literal, &hint.Pinyin, &hint.Meaning,
			&hint.Radical, &hint.Kind, &hint.NotePT, &hint.IsUserLogged,
		); err != nil {
			return nil, err
		}
		key := a + "|" + hint.Literal
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out[a] = append(out[a], hint)
	}
	return out, rows.Err()
}

// GetConfusablesForHanzi loads confusable hints for a single character (user confusions first).
func GetConfusablesForHanzi(ctx context.Context, pool *pgxpool.Pool, userID, literal string) ([]dictionary.ConfusableHint, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			c.hanzi_b,
			COALESCE(hb.pinyin_readings[1], ''),
			COALESCE(hb.meanings_en[1], ''),
			COALESCE(hb.radical, ''),
			c.kind,
			COALESCE(c.note_pt, ''),
			(c.user_id IS NOT NULL) AS is_user
		FROM public.hanzi_confusables c
		JOIN public.hanzi hb ON hb.literal = c.hanzi_b
		WHERE c.hanzi_a = $1
		  AND (c.user_id IS NULL OR ($2 <> '' AND c.user_id = $2::uuid))
		ORDER BY (c.user_id IS NOT NULL) DESC, c.hanzi_b ASC
	`, literal, userID)
	if err != nil {
		if strings.Contains(err.Error(), "hanzi_confusables") {
			return nil, nil
		}
		return nil, fmt.Errorf("falha ao buscar confusables de %s: %w", literal, err)
	}
	defer rows.Close()

	var out []dictionary.ConfusableHint
	seen := make(map[string]struct{})
	for rows.Next() {
		var h dictionary.ConfusableHint
		if err := rows.Scan(&h.Literal, &h.Pinyin, &h.Meaning, &h.Radical, &h.Kind, &h.NotePT, &h.IsUserLogged); err != nil {
			return nil, err
		}
		if _, dup := seen[h.Literal]; dup {
			continue
		}
		seen[h.Literal] = struct{}{}
		out = append(out, h)
	}
	return out, rows.Err()
}

// AddUserConfusable records a bidirectional personal confusion pair between two Hanzi.
func AddUserConfusable(ctx context.Context, pool *pgxpool.Pool, userID, hanziA, hanziB, notePT string) error {
	a, b, err := domain.ValidateConfusablePair(hanziA, hanziB)
	if err != nil {
		return err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := ensureHanziRowTx(ctx, tx, a, nil); err != nil {
		return err
	}
	if err := ensureHanziRowTx(ctx, tx, b, nil); err != nil {
		return err
	}

	note := strings.TrimSpace(notePT)
	if note == "" {
		note = fmt.Sprintf("Marcado por você: atenção para não confundir %s com %s", a, b)
	}

	for _, pair := range [][2]string{{a, b}, {b, a}} {
		_, err := tx.Exec(ctx, `
			INSERT INTO public.hanzi_confusables (user_id, hanzi_a, hanzi_b, kind, note_pt)
			VALUES ($1::uuid, $2, $3, 'user', $4)
			ON CONFLICT (user_id, hanzi_a, hanzi_b) DO UPDATE SET
				note_pt = EXCLUDED.note_pt
		`, userID, pair[0], pair[1], note)
		if err != nil {
			return fmt.Errorf("falha ao registrar confusão %s <-> %s: %w", pair[0], pair[1], err)
		}
	}

	return tx.Commit(ctx)
}

// RawExampleCandidate carries raw corpus sentence fields before i+1 scoring and ranking.
type RawExampleCandidate struct {
	Sentence   ExampleSentence
	HanziChars []string
	CharLen    int16
}

// RankIPlusOneCandidates scores and ranks corpus sentences by PT-BR availability, i+1 ratio, and HSK simplicity.
func RankIPlusOneCandidates(
	raw []RawExampleCandidate,
	targetSet map[string]struct{},
	known *dictionary.UserKnownSnapshot,
	limit int,
) []ExampleSentence {
	type scored struct {
		ex           ExampleSentence
		unknownOther int
		charLen      int16
	}
	candidates := make([]scored, 0, len(raw))
	for _, r := range raw {
		ex := r.Sentence
		otherTotal, otherKnown := 0, 0
		for _, ch := range r.HanziChars {
			if _, isTarget := targetSet[ch]; isTarget {
				continue
			}
			otherTotal++
			if known != nil {
				if cs, ok := known.Hanzi[ch]; ok && (cs.Reps > 0 || cs.State == domain.FSRSStateReview || cs.State == domain.FSRSStateLearning) {
					otherKnown++
				}
			}
		}

		unknownOther := otherTotal - otherKnown
		if otherTotal == 0 {
			ex.KnownPercent = 100
		} else {
			ex.KnownPercent = (otherKnown * 100) / otherTotal
		}
		ex.IsIPlusOne = unknownOther <= 1
		candidates = append(candidates, scored{
			ex:           ex,
			unknownOther: unknownOther,
			charLen:      r.CharLen,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		ci, cj := candidates[i], candidates[j]
		pti := ci.ex.TranslationPT != ""
		ptj := cj.ex.TranslationPT != ""
		if pti != ptj {
			return pti
		}
		if ci.ex.IsIPlusOne != cj.ex.IsIPlusOne {
			return ci.ex.IsIPlusOne
		}
		if ci.ex.KnownPercent != cj.ex.KnownPercent {
			return ci.ex.KnownPercent > cj.ex.KnownPercent
		}
		if ci.ex.HSKMaxLevel != cj.ex.HSKMaxLevel {
			return ci.ex.HSKMaxLevel < cj.ex.HSKMaxLevel
		}
		return ci.charLen < cj.charLen
	})

	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	out := make([]ExampleSentence, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.ex)
	}
	return out
}

// FindIPlusOneSentences finds Tatoeba example sentences containing targetText and ranks them
// by Portuguese availability and the user's i+1 Hanzi comprehension ratio.
func FindIPlusOneSentences(
	ctx context.Context,
	pool *pgxpool.Pool,
	targetText string,
	known *dictionary.UserKnownSnapshot,
	limit int,
) ([]ExampleSentence, error) {
	if limit <= 0 || limit > 10 {
		limit = 3
	}
	target := strings.TrimSpace(targetText)
	runes := domain.ExtractHanziRunes(target)
	if len(runes) == 0 {
		return nil, nil
	}

	seenTarget := make(map[string]struct{}, len(runes))
	reqChars := make([]string, 0, len(runes))
	for _, r := range runes {
		s := string(r)
		if _, dup := seenTarget[s]; !dup {
			seenTarget[s] = struct{}{}
			reqChars = append(reqChars, s)
		}
	}

	substrFilter := ""
	if utf8.RuneCountInString(target) >= 2 {
		substrFilter = target
	}

	rows, err := pool.Query(ctx, `
		SELECT
			tatoeba_id,
			chinese_text,
			pinyin_text,
			COALESCE(translation_pt, ''),
			COALESCE(translation_en, ''),
			hanzi_chars,
			char_len,
			COALESCE(hsk_max_level, 7)
		FROM public.corpus_sentences
		WHERE hanzi_chars @> $1::text[]
		  AND ($2 = '' OR chinese_text LIKE '%' || $2 || '%')
		ORDER BY (translation_pt IS NOT NULL) DESC,
		         COALESCE(hsk_max_level, 7) ASC,
		         char_len ASC
		LIMIT 32
	`, reqChars, substrFilter)
	if err != nil {
		if strings.Contains(err.Error(), "corpus_sentences") {
			return nil, nil
		}
		return nil, fmt.Errorf("falha ao buscar frases Tatoeba para %s: %w", target, err)
	}
	defer rows.Close()

	var raw []RawExampleCandidate
	for rows.Next() {
		var cand RawExampleCandidate
		if err := rows.Scan(
			&cand.Sentence.TatoebaID, &cand.Sentence.ChineseText, &cand.Sentence.PinyinText,
			&cand.Sentence.TranslationPT, &cand.Sentence.TranslationEN,
			&cand.HanziChars, &cand.CharLen, &cand.Sentence.HSKMaxLevel,
		); err != nil {
			return nil, err
		}
		raw = append(raw, cand)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return RankIPlusOneCandidates(raw, seenTarget, known, limit), nil
}

// ListGameSentences fetches short HSK-friendly Tatoeba sentences ranked by known Hanzi comprehension for active games.
func ListGameSentences(ctx context.Context, pool *pgxpool.Pool, known *dictionary.UserKnownSnapshot, limit int) ([]ExampleSentence, error) {
	if limit <= 0 || limit > 40 {
		limit = 12
	}
	rows, err := pool.Query(ctx, `
		SELECT
			tatoeba_id,
			chinese_text,
			pinyin_text,
			COALESCE(translation_pt, ''),
			COALESCE(translation_en, ''),
			hanzi_chars,
			char_len,
			COALESCE(hsk_max_level, 7)
		FROM public.corpus_sentences
		WHERE char_len BETWEEN 4 AND 16
		ORDER BY (translation_pt IS NOT NULL) DESC,
		         COALESCE(hsk_max_level, 7) ASC,
		         char_len ASC
		LIMIT 120
	`)
	if err != nil {
		if strings.Contains(err.Error(), "corpus_sentences") {
			return nil, nil
		}
		return nil, fmt.Errorf("falha ao listar frases para jogos: %w", err)
	}
	defer rows.Close()

	var raw []RawExampleCandidate
	for rows.Next() {
		var cand RawExampleCandidate
		if err := rows.Scan(
			&cand.Sentence.TatoebaID, &cand.Sentence.ChineseText, &cand.Sentence.PinyinText,
			&cand.Sentence.TranslationPT, &cand.Sentence.TranslationEN,
			&cand.HanziChars, &cand.CharLen, &cand.Sentence.HSKMaxLevel,
		); err != nil {
			return nil, err
		}
		raw = append(raw, cand)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return RankIPlusOneCandidates(raw, nil, known, limit), nil
}

// ListRadicals returns Kangxi radicals filtered by search text and stroke count with user progress.
func ListRadicals(ctx context.Context, pool *pgxpool.Pool, userID, search string, strokeFilter int) ([]RadicalSummary, error) {
	settings, err := GetUserSettings(ctx, pool, userID)
	if err != nil {
		return nil, err
	}
	q := strings.TrimSpace(search)
	likePat := "%" + q + "%"

	rows, err := pool.Query(ctx, `
		SELECT
			r.radical,
			r.kangxi_number,
			r.variants,
			r.stroke_count,
			r.pinyin,
			r.name_pt,
			r.meaning_pt,
			COUNT(h.literal) AS total_hanzi,
			COUNT(h.literal) FILTER (WHERE h.hsk_level_min IS NOT NULL) AS hsk_hanzi,
			COUNT(h.literal) FILTER (WHERE COALESCE(uc.has_card, false)) AS unlocked_hanzi,
			COUNT(h.literal) FILTER (WHERE COALESCE(uc.is_ready, false)) AS ready_hanzi
		FROM public.radicals r
		LEFT JOIN public.hanzi h
		  ON h.radical = r.radical OR h.radical = ANY(r.variants)
		LEFT JOIN LATERAL (
			SELECT
				COUNT(*) > 0 AS has_card,
				COALESCE(BOOL_OR(c.reps > 0 AND c.stability >= $2), false) AS is_ready
			FROM public.cards c
			WHERE c.user_id = $1::uuid
			  AND c.subject_type = 'hanzi'
			  AND c.hanzi_literal = h.literal
		) uc ON true
		WHERE ($3 = 0 OR r.stroke_count = $3)
		  AND (
			$4 = ''
			OR r.radical = $4
			OR $4 = ANY(r.variants)
			OR r.pinyin ILIKE $5
			OR r.name_pt ILIKE $5
			OR r.meaning_pt ILIKE $5
		  )
		GROUP BY r.radical, r.kangxi_number, r.variants, r.stroke_count, r.pinyin, r.name_pt, r.meaning_pt
		ORDER BY r.stroke_count ASC, r.kangxi_number ASC
	`, userID, settings.HanziUnlockMinStab, strokeFilter, q, likePat)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar radicais: %w", err)
	}
	defer rows.Close()

	var list []RadicalSummary
	for rows.Next() {
		var rs RadicalSummary
		if err := rows.Scan(
			&rs.Radical, &rs.KangxiNumber, &rs.Variants, &rs.StrokeCount,
			&rs.Pinyin, &rs.NamePT, &rs.MeaningPT,
			&rs.TotalHanzi, &rs.HSKHanzi, &rs.UnlockedHanzi, &rs.ReadyHanzi,
		); err != nil {
			return nil, err
		}
		list = append(list, rs)
	}
	return list, rows.Err()
}

// GetRadicalDetail returns a radical's metadata and up to 80 Hanzi containing that radical.
func GetRadicalDetail(ctx context.Context, pool *pgxpool.Pool, userID, radicalChar string) (RadicalDetail, error) {
	var rd RadicalDetail
	err := pool.QueryRow(ctx, `
		SELECT radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt
		FROM public.radicals
		WHERE radical = $1 OR $1 = ANY(variants)
		ORDER BY (radical = $1) DESC
		LIMIT 1
	`, radicalChar).Scan(
		&rd.Summary.Radical, &rd.Summary.KangxiNumber, &rd.Summary.Variants,
		&rd.Summary.StrokeCount, &rd.Summary.Pinyin, &rd.Summary.NamePT, &rd.Summary.MeaningPT,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return rd, domain.ErrNotFound
		}
		return rd, fmt.Errorf("falha ao buscar radical %s: %w", radicalChar, err)
	}

	rows, err := pool.Query(ctx, `
		SELECT
			h.literal,
			COALESCE(h.pinyin_readings[1], ''),
			COALESCE(h.meanings_en[1], ''),
			COALESCE(h.stroke_count, 0),
			COALESCE(h.hsk_level_min, 0),
			COALESCE((
				SELECT c.state::text
				FROM public.cards c
				WHERE c.user_id = $1::uuid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
				ORDER BY c.stability DESC
				LIMIT 1
			), 'none') AS card_status
		FROM public.hanzi h
		WHERE h.radical = $2 OR h.radical = ANY($3::text[])
		ORDER BY COALESCE(h.hsk_level_min, 99) ASC,
		         h.is_standalone_word DESC,
		         COALESCE(h.stroke_count, 99) ASC,
		         h.literal ASC
		LIMIT 80
	`, userID, rd.Summary.Radical, rd.Summary.Variants)
	if err != nil {
		return rd, fmt.Errorf("falha ao listar Hanzi do radical %s: %w", radicalChar, err)
	}
	defer rows.Close()

	for rows.Next() {
		var item RadicalHanziItem
		if err := rows.Scan(&item.Literal, &item.Pinyin, &item.Meaning, &item.StrokeCount, &item.HSKLevelMin, &item.CardStatus); err != nil {
			return rd, err
		}
		rd.HanziList = append(rd.HanziList, item)
	}
	return rd, rows.Err()
}

// UnlockRadicalHanzi activates up to batchSize unstudied Hanzi belonging to radicalChar in the user's SRS.
func UnlockRadicalHanzi(ctx context.Context, pool *pgxpool.Pool, userID, radicalChar string, batchSize int) (int, error) {
	if batchSize <= 0 || batchSize > 50 {
		batchSize = 10
	}

	var canonical string
	var variants []string
	err := pool.QueryRow(ctx, `
		SELECT radical, variants
		FROM public.radicals
		WHERE radical = $1 OR $1 = ANY(variants)
		ORDER BY (radical = $1) DESC
		LIMIT 1
	`, radicalChar).Scan(&canonical, &variants)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrNotFound
		}
		return 0, err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	hanziFacets, _, _, err := loadUserCardPrefsTx(ctx, tx, userID)
	if err != nil {
		return 0, err
	}
	if len(hanziFacets) == 0 {
		hanziFacets = []string{"meaning"}
	}

	rows, err := tx.Query(ctx, `
		SELECT h.literal
		FROM public.hanzi h
		WHERE (h.radical = $1 OR h.radical = ANY($2::text[]))
		  AND NOT EXISTS (
			SELECT 1 FROM public.cards c
			WHERE c.user_id = $3::uuid AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
			  AND c.facet <> 'write'
		  )
		ORDER BY COALESCE(h.hsk_level_min, 99) ASC,
		         h.is_standalone_word DESC,
		         COALESCE(h.stroke_count, 99) ASC,
		         h.literal ASC
		LIMIT $4
	`, canonical, variants, userID, batchSize)
	if err != nil {
		return 0, err
	}
	var literals []string
	for rows.Next() {
		var lit string
		if err := rows.Scan(&lit); err == nil {
			literals = append(literals, lit)
		}
	}
	rows.Close()

	created := 0
	for _, lit := range literals {
		added := false
		for _, f := range hanziFacets {
			tag, err := tx.Exec(ctx, `
				INSERT INTO public.cards (user_id, subject_type, hanzi_literal, facet)
				VALUES ($1::uuid, 'hanzi', $2, $3::card_facet)
				ON CONFLICT (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id) DO NOTHING
			`, userID, lit, f)
			if err != nil {
				return 0, err
			}
			if tag.RowsAffected() > 0 {
				added = true
			}
		}
		if added {
			created++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return created, nil
}
