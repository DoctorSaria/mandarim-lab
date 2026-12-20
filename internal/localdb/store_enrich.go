package localdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// LoadConfusablesMap loads global and user-logged confusable hints keyed by hanzi_a.
func (s *Store) LoadConfusablesMap(ctx context.Context, userID string) (map[string][]dictionary.ConfusableHint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			c.hanzi_a, c.hanzi_b,
			COALESCE(hb.pinyin_readings, '[]'),
			COALESCE(hb.meanings_en, '[]'),
			COALESCE(hb.radical, ''),
			c.kind, c.note_pt,
			(c.user_id <> '') AS is_user
		FROM hanzi_confusables c
		JOIN hanzi hb ON hb.literal = c.hanzi_b
		WHERE c.user_id = '' OR (? <> '' AND c.user_id = ?)
		ORDER BY (c.user_id <> '') DESC, c.hanzi_b ASC
	`, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao carregar hanzi_confusables SQLite: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]dictionary.ConfusableHint, 256)
	seen := make(map[string]struct{})
	for rows.Next() {
		var a, pyJSON, meanJSON string
		var hint dictionary.ConfusableHint
		var isUser int
		if err := rows.Scan(
			&a, &hint.Literal, &pyJSON, &meanJSON,
			&hint.Radical, &hint.Kind, &hint.NotePT, &isUser,
		); err != nil {
			return nil, err
		}
		if pys := unmarshalStringSlice(pyJSON); len(pys) > 0 {
			hint.Pinyin = pys[0]
		}
		if ms := unmarshalStringSlice(meanJSON); len(ms) > 0 {
			hint.Meaning = ms[0]
		}
		hint.IsUserLogged = isUser != 0
		key := a + "|" + hint.Literal
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out[a] = append(out[a], hint)
	}
	return out, rows.Err()
}

// GetConfusablesForHanzi loads confusable hints for a single character.
func (s *Store) GetConfusablesForHanzi(ctx context.Context, userID, literal string) ([]dictionary.ConfusableHint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			c.hanzi_b,
			COALESCE(hb.pinyin_readings, '[]'),
			COALESCE(hb.meanings_en, '[]'),
			COALESCE(hb.radical, ''),
			c.kind, c.note_pt,
			(c.user_id <> '') AS is_user
		FROM hanzi_confusables c
		JOIN hanzi hb ON hb.literal = c.hanzi_b
		WHERE c.hanzi_a = ?
		  AND (c.user_id = '' OR (? <> '' AND c.user_id = ?))
		ORDER BY (c.user_id <> '') DESC, c.hanzi_b ASC
	`, literal, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []dictionary.ConfusableHint
	seen := make(map[string]struct{})
	for rows.Next() {
		var pyJSON, meanJSON string
		var h dictionary.ConfusableHint
		var isUser int
		if err := rows.Scan(&h.Literal, &pyJSON, &meanJSON, &h.Radical, &h.Kind, &h.NotePT, &isUser); err != nil {
			return nil, err
		}
		if pys := unmarshalStringSlice(pyJSON); len(pys) > 0 {
			h.Pinyin = pys[0]
		}
		if ms := unmarshalStringSlice(meanJSON); len(ms) > 0 {
			h.Meaning = ms[0]
		}
		h.IsUserLogged = isUser != 0
		if _, dup := seen[h.Literal]; dup {
			continue
		}
		seen[h.Literal] = struct{}{}
		out = append(out, h)
	}
	return out, rows.Err()
}

// AddUserConfusable records a bidirectional personal confusion pair locally and queues it to sync_outbox.
func (s *Store) AddUserConfusable(ctx context.Context, userID, hanziA, hanziB, notePT string) error {
	a, b, err := domain.ValidateConfusablePair(hanziA, hanziB)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := ensureHanziLocalTx(ctx, tx, a, nil); err != nil {
		return err
	}
	if err := ensureHanziLocalTx(ctx, tx, b, nil); err != nil {
		return err
	}

	note := strings.TrimSpace(notePT)
	if note == "" {
		note = fmt.Sprintf("Marcado por você: atenção para não confundir %s com %s", a, b)
	}
	nowStr := formatTimeUTC(time.Now().UTC())

	for _, pair := range [][2]string{{a, b}, {b, a}} {
		id := newUUID()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO hanzi_confusables (id, user_id, hanzi_a, hanzi_b, kind, note_pt, created_at)
			VALUES (?, ?, ?, ?, 'user', ?, ?)
			ON CONFLICT(user_id, hanzi_a, hanzi_b) DO UPDATE SET
				note_pt = excluded.note_pt
		`, id, userID, pair[0], pair[1], note, nowStr); err != nil {
			return err
		}
		if err := enqueueOutboxTx(ctx, tx, outboxEvent{
			EntityType: "confusable",
			EntityID:   userID + "|" + pair[0] + "|" + pair[1],
			Op:         "upsert",
			Payload: map[string]any{
				"user_id": userID,
				"hanzi_a": pair[0],
				"hanzi_b": pair[1],
				"kind":    "user",
				"note_pt": note,
			},
		}); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// FindIPlusOneSentences queries the local inverted index corpus_sentence_hanzi and ranks by PT-BR + i+1.
func (s *Store) FindIPlusOneSentences(
	ctx context.Context,
	targetText string,
	known *dictionary.UserKnownSnapshot,
	limit int,
) ([]supabase.ExampleSentence, error) {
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
		ch := string(r)
		if _, dup := seenTarget[ch]; !dup {
			seenTarget[ch] = struct{}{}
			reqChars = append(reqChars, ch)
		}
	}

	// Build dynamic intersection over corpus_sentence_hanzi for fast offline lookup.
	var joins strings.Builder
	args := make([]any, 0, len(reqChars)+2)
	for i, ch := range reqChars {
		if i == 0 {
			joins.WriteString("JOIN corpus_sentence_hanzi csh0 ON csh0.tatoeba_id = cs.tatoeba_id AND csh0.hanzi_char = ? ")
		} else {
			fmt.Fprintf(&joins, "JOIN corpus_sentence_hanzi csh%d ON csh%d.tatoeba_id = cs.tatoeba_id AND csh%d.hanzi_char = ? ", i, i, i)
		}
		args = append(args, ch)
	}

	substr := ""
	if utf8.RuneCountInString(target) >= 2 {
		substr = target
	}
	args = append(args, substr, "%"+substr+"%")

	query := fmt.Sprintf(`
		SELECT
			cs.tatoeba_id, cs.chinese_text, cs.pinyin_text,
			cs.translation_pt, cs.translation_en,
			cs.hanzi_chars, cs.char_len, cs.hsk_max_level
		FROM corpus_sentences cs
		%s
		WHERE (? = '' OR cs.chinese_text LIKE ?)
		ORDER BY (cs.translation_pt <> '') DESC,
		         CASE WHEN cs.hsk_max_level = 0 THEN 7 ELSE cs.hsk_max_level END ASC,
		         cs.char_len ASC
		LIMIT 40
	`, joins.String())

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("falha ao buscar frases Tatoeba SQLite para %s: %w", target, err)
	}
	defer rows.Close()

	var raw []supabase.RawExampleCandidate
	for rows.Next() {
		var ex supabase.ExampleSentence
		var charsJSON string
		var cLen, hskMax int
		if err := rows.Scan(
			&ex.TatoebaID, &ex.ChineseText, &ex.PinyinText,
			&ex.TranslationPT, &ex.TranslationEN,
			&charsJSON, &cLen, &hskMax,
		); err != nil {
			return nil, err
		}
		ex.HSKMaxLevel = int16(hskMax)
		raw = append(raw, supabase.RawExampleCandidate{
			Sentence:   ex,
			HanziChars: unmarshalStringSlice(charsJSON),
			CharLen:    int16(cLen),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return supabase.RankIPlusOneCandidates(raw, seenTarget, known, limit), nil
}

// ListGameSentences fetches short Tatoeba sentences ranked by user's known Hanzi from offline SQLite.
func (s *Store) ListGameSentences(ctx context.Context, known *dictionary.UserKnownSnapshot, limit int) ([]supabase.ExampleSentence, error) {
	if limit <= 0 || limit > 40 {
		limit = 12
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			tatoeba_id, chinese_text, pinyin_text,
			translation_pt, translation_en,
			hanzi_chars, char_len, hsk_max_level
		FROM corpus_sentences
		WHERE char_len BETWEEN 4 AND 16
		ORDER BY (translation_pt <> '') DESC,
		         CASE WHEN hsk_max_level = 0 THEN 7 ELSE hsk_max_level END ASC,
		         char_len ASC
		LIMIT 120
	`)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar frases para jogos SQLite: %w", err)
	}
	defer rows.Close()

	var raw []supabase.RawExampleCandidate
	for rows.Next() {
		var ex supabase.ExampleSentence
		var charsJSON string
		var cLen, hskMax int
		if err := rows.Scan(
			&ex.TatoebaID, &ex.ChineseText, &ex.PinyinText,
			&ex.TranslationPT, &ex.TranslationEN,
			&charsJSON, &cLen, &hskMax,
		); err != nil {
			return nil, err
		}
		ex.HSKMaxLevel = int16(hskMax)
		raw = append(raw, supabase.RawExampleCandidate{
			Sentence:   ex,
			HanziChars: unmarshalStringSlice(charsJSON),
			CharLen:    int16(cLen),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return supabase.RankIPlusOneCandidates(raw, nil, known, limit), nil
}

// ListRadicals lists Kangxi radicals filtered by search text and stroke count with user progress.
func (s *Store) ListRadicals(ctx context.Context, userID, search string, strokeFilter int) ([]supabase.RadicalSummary, error) {
	cfg, err := s.GetUserSettings(ctx, userID)
	if err != nil {
		return nil, err
	}

	// Build fast per-radical counts in memory using two small indexed queries instead of a quadratic join.
	radRows, err := s.db.QueryContext(ctx, `
		SELECT radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt
		FROM radicals
		WHERE (? = 0 OR stroke_count = ?)
		ORDER BY stroke_count ASC, kangxi_number ASC
	`, strokeFilter, strokeFilter)
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(search))
	var list []supabase.RadicalSummary
	radToIndex := make(map[string]int, 256)

	for radRows.Next() {
		var rs supabase.RadicalSummary
		var varJSON string
		if err := radRows.Scan(
			&rs.Radical, &rs.KangxiNumber, &varJSON, &rs.StrokeCount,
			&rs.Pinyin, &rs.NamePT, &rs.MeaningPT,
		); err != nil {
			_ = radRows.Close()
			return nil, err
		}
		rs.Variants = unmarshalStringSlice(varJSON)

		if q != "" {
			matched := rs.Radical == strings.TrimSpace(search) ||
				strings.Contains(strings.ToLower(rs.Pinyin), q) ||
				strings.Contains(strings.ToLower(rs.NamePT), q) ||
				strings.Contains(strings.ToLower(rs.MeaningPT), q)
			if !matched {
				for _, v := range rs.Variants {
					if v == strings.TrimSpace(search) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}

		idx := len(list)
		list = append(list, rs)
		radToIndex[rs.Radical] = idx
		for _, v := range rs.Variants {
			if _, exists := radToIndex[v]; !exists {
				radToIndex[v] = idx
			}
		}
	}
	if err := radRows.Err(); err != nil {
		_ = radRows.Close()
		return nil, err
	}
	if err := radRows.Close(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return list, nil
	}

	hRows, err := s.db.QueryContext(ctx, `
		SELECT
			h.radical,
			h.hsk_level_min,
			EXISTS (SELECT 1 FROM cards c WHERE c.user_id = ? AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal) AS has_card,
			EXISTS (SELECT 1 FROM cards c WHERE c.user_id = ? AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal AND c.reps > 0 AND c.stability >= ?) AS is_ready
		FROM hanzi h
		WHERE h.radical <> ''
	`, userID, userID, cfg.HanziUnlockMinStab)
	if err != nil {
		return nil, err
	}
	defer hRows.Close()

	for hRows.Next() {
		var rad string
		var hskMin, hasCard, isReady int
		if err := hRows.Scan(&rad, &hskMin, &hasCard, &isReady); err != nil {
			return nil, err
		}
		idx, ok := radToIndex[rad]
		if !ok {
			continue
		}
		list[idx].TotalHanzi++
		if hskMin >= 1 && hskMin <= 7 {
			list[idx].HSKHanzi++
		}
		if hasCard != 0 {
			list[idx].UnlockedHanzi++
		}
		if isReady != 0 {
			list[idx].ReadyHanzi++
		}
	}
	return list, hRows.Err()
}

// GetRadicalDetail returns a radical's metadata and up to 80 member Hanzi ordered by HSK level.
func (s *Store) GetRadicalDetail(ctx context.Context, userID, radicalChar string) (supabase.RadicalDetail, error) {
	var rd supabase.RadicalDetail
	var varJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT radical, kangxi_number, variants, stroke_count, pinyin, name_pt, meaning_pt
		FROM radicals
		WHERE radical = ?
		   OR EXISTS (SELECT 1 FROM json_each(variants) j WHERE j.value = ?)
		ORDER BY (radical = ?) DESC
		LIMIT 1
	`, radicalChar, radicalChar, radicalChar).Scan(
		&rd.Summary.Radical, &rd.Summary.KangxiNumber, &varJSON,
		&rd.Summary.StrokeCount, &rd.Summary.Pinyin, &rd.Summary.NamePT, &rd.Summary.MeaningPT,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return rd, domain.ErrNotFound
	}
	if err != nil {
		return rd, err
	}
	rd.Summary.Variants = unmarshalStringSlice(varJSON)

	placeholders, args := radicalMatchClause(rd.Summary.Radical, rd.Summary.Variants)
	queryArgs := append([]any{userID}, args...)
	query := fmt.Sprintf(`
		SELECT
			h.literal, h.pinyin_readings, h.meanings_en, h.stroke_count, h.hsk_level_min,
			COALESCE((
				SELECT c.state FROM cards c
				WHERE c.user_id = ? AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
				ORDER BY c.stability DESC
				LIMIT 1
			), 'none') AS card_status
		FROM hanzi h
		WHERE h.radical IN (%s)
		ORDER BY CASE WHEN h.hsk_level_min = 0 THEN 99 ELSE h.hsk_level_min END ASC,
		         h.is_standalone_word DESC,
		         CASE WHEN h.stroke_count = 0 THEN 99 ELSE h.stroke_count END ASC,
		         h.literal ASC
		LIMIT 80
	`, placeholders)

	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return rd, err
	}
	defer rows.Close()

	for rows.Next() {
		var item supabase.RadicalHanziItem
		var pyJSON, meanJSON string
		if err := rows.Scan(&item.Literal, &pyJSON, &meanJSON, &item.StrokeCount, &item.HSKLevelMin, &item.CardStatus); err != nil {
			return rd, err
		}
		if pys := unmarshalStringSlice(pyJSON); len(pys) > 0 {
			item.Pinyin = pys[0]
		}
		if ms := unmarshalStringSlice(meanJSON); len(ms) > 0 {
			item.Meaning = ms[0]
		}
		rd.HanziList = append(rd.HanziList, item)
	}
	return rd, rows.Err()
}

// UnlockRadicalHanzi activates up to batchSize unstudied Hanzi belonging to radicalChar locally + outbox.
func (s *Store) UnlockRadicalHanzi(ctx context.Context, userID, radicalChar string, batchSize int) (int, error) {
	if batchSize <= 0 || batchSize > 50 {
		batchSize = 10
	}

	var canonical, varJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT radical, variants
		FROM radicals
		WHERE radical = ?
		   OR EXISTS (SELECT 1 FROM json_each(variants) j WHERE j.value = ?)
		ORDER BY (radical = ?) DESC
		LIMIT 1
	`, radicalChar, radicalChar, radicalChar).Scan(&canonical, &varJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	variants := unmarshalStringSlice(varJSON)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	hFacets, _, _, err := loadUserPrefsLocalTx(ctx, tx, userID)
	if err != nil {
		return 0, err
	}
	if len(hFacets) == 0 {
		hFacets = []string{"meaning"}
	}

	placeholders, radArgs := radicalMatchClause(canonical, variants)
	qArgs := append(radArgs, userID, batchSize)
	query := fmt.Sprintf(`
		SELECT h.literal
		FROM hanzi h
		WHERE h.radical IN (%s)
		  AND NOT EXISTS (
			SELECT 1 FROM cards c
			WHERE c.user_id = ? AND c.subject_type = 'hanzi' AND c.hanzi_literal = h.literal
			  AND c.facet <> 'write'
		  )
		ORDER BY CASE WHEN h.hsk_level_min = 0 THEN 99 ELSE h.hsk_level_min END ASC,
		         h.is_standalone_word DESC,
		         CASE WHEN h.stroke_count = 0 THEN 99 ELSE h.stroke_count END ASC,
		         h.literal ASC
		LIMIT ?
	`, placeholders)

	rows, err := tx.QueryContext(ctx, query, qArgs...)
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
	now := time.Now().UTC()
	for _, lit := range literals {
		added := false
		for _, f := range hFacets {
			_, ok, err := insertCardLocalTx(ctx, tx, domain.Card{
				ID:           newUUID(),
				UserID:       userID,
				SubjectType:  domain.CardSubjectHanzi,
				HanziLiteral: lit,
				Facet:        domain.CardFacet(f),
				State:        domain.FSRSStateNew,
				DueAt:        now,
			})
			if err != nil {
				return 0, err
			}
			if ok {
				added = true
			}
		}
		if added {
			created++
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return created, nil
}

func radicalMatchClause(canonical string, variants []string) (string, []any) {
	vals := make([]string, 0, 1+len(variants))
	seen := make(map[string]struct{})
	for _, r := range append([]string{canonical}, variants...) {
		if r == "" {
			continue
		}
		if _, ok := seen[r]; !ok {
			seen[r] = struct{}{}
			vals = append(vals, r)
		}
	}
	if len(vals) == 0 {
		return "?", []any{canonical}
	}
	ph := make([]string, len(vals))
	args := make([]any, len(vals))
	for i, v := range vals {
		ph[i] = "?"
		args[i] = v
	}
	return strings.Join(ph, ", "), args
}
