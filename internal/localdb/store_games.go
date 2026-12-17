package localdb

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// GetGameProgressSummary aggregates XP, level, mastered sentences, and custom sentence counts.
func (s *Store) GetGameProgressSummary(ctx context.Context, userID string) (supabase.GameProgressSummary, error) {
	summary := supabase.GameProgressSummary{
		Level:       1,
		NextLevelXP: 250,
	}
	if userID == "" {
		return summary, nil
	}

	var totalXP, mastered, seen int
	if err := s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(pass_count * 25 + mastery_tier * 15), 0),
			COALESCE(SUM(CASE WHEN pass_count > 0 THEN 1 ELSE 0 END), 0),
			COUNT(*)
		FROM game_sentence_progress
		WHERE user_id = ?
	`, userID).Scan(&totalXP, &mastered, &seen); err != nil {
		return summary, fmt.Errorf("falha ao consultar progresso dos jogos: %w", err)
	}

	var customCnt int
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM custom_game_sentences WHERE user_id = ?
	`, userID).Scan(&customCnt); err != nil {
		return summary, fmt.Errorf("falha ao contar frases customizadas: %w", err)
	}

	summary.TotalXP = totalXP
	summary.Level = 1 + (totalXP / 250)
	summary.LevelXP = totalXP % 250
	summary.MasteredCount = mastered
	summary.SeenCount = seen
	summary.CustomCount = customCnt
	return summary, nil
}

// RecordGameSentenceResult records a sentence attempt locally for anti-repetition cooldown and XP.
func (s *Store) RecordGameSentenceResult(ctx context.Context, userID, sentenceKey, challengeType string, correct bool) (supabase.GameProgressSummary, error) {
	key := strings.TrimSpace(sentenceKey)
	if userID == "" || key == "" {
		return s.GetGameProgressSummary(ctx, userID)
	}

	passDelta := 0
	failDelta := 0
	tier := 0
	if correct {
		passDelta = 1
		switch challengeType {
		case "typing", "cloze":
			tier = 2
		default:
			tier = 1
		}
	} else {
		failDelta = 1
	}

	nowStr := formatTimeUTC(time.Now().UTC())
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO game_sentence_progress (user_id, sentence_key, seen_count, pass_count, fail_count, mastery_tier, last_seen_at)
		VALUES (?, ?, 1, ?, ?, ?, ?)
		ON CONFLICT(user_id, sentence_key) DO UPDATE SET
			seen_count   = game_sentence_progress.seen_count + 1,
			pass_count   = game_sentence_progress.pass_count + excluded.pass_count,
			fail_count   = game_sentence_progress.fail_count + excluded.fail_count,
			mastery_tier = MAX(game_sentence_progress.mastery_tier, excluded.mastery_tier),
			last_seen_at = excluded.last_seen_at
	`, userID, key, passDelta, failDelta, tier, nowStr); err != nil {
		return supabase.GameProgressSummary{}, fmt.Errorf("falha ao salvar progresso da frase no jogo: %w", err)
	}

	return s.GetGameProgressSummary(ctx, userID)
}

// ListCustomGameSentences lists sentences manually added by the user for game practice.
func (s *Store) ListCustomGameSentences(ctx context.Context, userID string, limit int) ([]supabase.CustomGameSentence, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, chinese_text, pinyin_text, translation_pt, source_note, created_at
		FROM custom_game_sentences
		WHERE user_id = ?
		ORDER BY created_at DESC
		LIMIT ?
	`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar frases customizadas: %w", err)
	}
	defer rows.Close()

	var out []supabase.CustomGameSentence
	for rows.Next() {
		var item supabase.CustomGameSentence
		var createdStr string
		if err := rows.Scan(&item.ID, &item.ChineseText, &item.PinyinText, &item.TranslationPT, &item.SourceNote, &createdStr); err != nil {
			return nil, err
		}
		item.CreatedAt = parseTimeUTC(createdStr)
		out = append(out, item)
	}
	return out, rows.Err()
}

// AddCustomGameSentence saves a user-supplied real-world/internet sentence for immediate game practice.
func (s *Store) AddCustomGameSentence(ctx context.Context, userID, chineseText, pinyinText, translationPT, sourceNote string) (supabase.CustomGameSentence, error) {
	var item supabase.CustomGameSentence
	zh := strings.TrimSpace(chineseText)
	if len(domain.ExtractHanziRunes(zh)) < 2 {
		return item, fmt.Errorf("%w: informe uma frase com pelo menos 2 Hanzi", domain.ErrInvalidInput)
	}
	if utf8.RuneCountInString(zh) > 120 {
		return item, fmt.Errorf("%w: frase muito longa (máximo 120 caracteres)", domain.ErrInvalidInput)
	}

	id := newUUID()
	now := time.Now().UTC()
	nowStr := formatTimeUTC(now)
	py := strings.TrimSpace(pinyinText)
	pt := strings.TrimSpace(translationPT)
	note := strings.TrimSpace(sourceNote)

	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO custom_game_sentences (id, user_id, chinese_text, pinyin_text, translation_pt, source_note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, id, userID, zh, py, pt, note, nowStr); err != nil {
		return item, fmt.Errorf("falha ao salvar frase customizada: %w", err)
	}

	return supabase.CustomGameSentence{
		ID:            id,
		ChineseText:   zh,
		PinyinText:    py,
		TranslationPT: pt,
		SourceNote:    note,
		CreatedAt:     now,
	}, nil
}

// DeleteCustomGameSentence removes a custom user sentence from the game deck.
func (s *Store) DeleteCustomGameSentence(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM custom_game_sentences WHERE user_id = ? AND id = ?
	`, userID, strings.TrimSpace(id))
	if err != nil {
		return fmt.Errorf("falha ao excluir frase customizada: %w", err)
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ListProgressiveGameCandidates assembles a diverse pool of custom, mined, user-hanzi-linked,
// PT-BR, and broad EN+PT Tatoeba sentences with progress metadata to eliminate repetition.
func (s *Store) ListProgressiveGameCandidates(
	ctx context.Context,
	userID string,
	known *dictionary.UserKnownSnapshot,
	track string,
	limit int,
) ([]supabase.GameCandidateSentence, error) {
	if limit <= 0 || limit > 1200 {
		limit = 900
	}

	progressByKey := make(map[string]supabase.SentenceProgressRecord, 128)
	if userID != "" {
		pRows, err := s.db.QueryContext(ctx, `
			SELECT sentence_key, seen_count, pass_count, fail_count, mastery_tier, last_seen_at
			FROM game_sentence_progress
			WHERE user_id = ?
		`, userID)
		if err != nil {
			return nil, fmt.Errorf("falha ao carregar histórico de frases do jogo: %w", err)
		}
		for pRows.Next() {
			var rec supabase.SentenceProgressRecord
			var seenStr string
			if err := pRows.Scan(&rec.SentenceKey, &rec.SeenCount, &rec.PassCount, &rec.FailCount, &rec.MasteryTier, &seenStr); err != nil {
				pRows.Close()
				return nil, err
			}
			rec.LastSeenAt = parseTimeUTC(seenStr)
			progressByKey[rec.SentenceKey] = rec
		}
		pRows.Close()
	}

	seenTexts := make(map[string]struct{}, limit)
	candidates := make([]supabase.GameCandidateSentence, 0, 256)
	appendCandidate := func(c supabase.GameCandidateSentence) {
		norm := strings.TrimSpace(c.ChineseText)
		if norm == "" {
			return
		}
		if _, dup := seenTexts[norm]; dup {
			return
		}
		seenTexts[norm] = struct{}{}
		if len(c.HanziChars) == 0 {
			for _, r := range domain.ExtractHanziRunes(norm) {
				c.HanziChars = append(c.HanziChars, string(r))
			}
		}
		if c.CharLen == 0 {
			c.CharLen = utf8.RuneCountInString(norm)
		}
		if pr, ok := progressByKey[c.SentenceKey]; ok {
			c.Progress = pr
		}
		candidates = append(candidates, c)
	}

	// 1. User's custom internet/real-world sentences
	customList, err := s.ListCustomGameSentences(ctx, userID, 100)
	if err == nil {
		for _, item := range customList {
			appendCandidate(supabase.GameCandidateSentence{
				ExampleSentence: supabase.ExampleSentence{
					ChineseText:   item.ChineseText,
					PinyinText:    item.PinyinText,
					TranslationPT: item.TranslationPT,
				},
				SentenceKey: "custom:" + item.ID,
				Source:      "custom",
				SourceNote:  item.SourceNote,
			})
		}
	}

	// 2. User's mined sentences from browser extension / reader (never raw game_ocr menu dumps, always translated & concise)
	if userID != "" {
		mRows, mErr := s.db.QueryContext(ctx, `
			SELECT id, chinese_text, pinyin_text, translation_text, source_title
			FROM sentences
			WHERE user_id = ?
			  AND source_type <> 'game_ocr'
			  AND trim(translation_text) <> ''
			  AND length(chinese_text) BETWEEN 4 AND 18
			ORDER BY created_at DESC
			LIMIT 40
		`, userID)
		if mErr == nil {
			for mRows.Next() {
				var id, zh, py, tr, title string
				if err := mRows.Scan(&id, &zh, &py, &tr, &title); err != nil {
					break
				}
				appendCandidate(supabase.GameCandidateSentence{
					ExampleSentence: supabase.ExampleSentence{
						ChineseText:   zh,
						PinyinText:    py,
						TranslationPT: tr,
					},
					SentenceKey: "mined:" + id,
					Source:      "mined",
					SourceNote:  title,
				})
			}
			mRows.Close()
		}
	}

	if track == "custom" {
		return candidates, nil
	}

	// 3A. Corpus sentences containing Hanzi the user has studied (even across any HSK level!)
	if known != nil && len(known.Hanzi) > 0 {
		sampleHanzi := sampleKnownHanzi(known, 30)
		if len(sampleHanzi) > 0 {
			placeholders := strings.Repeat("?,", len(sampleHanzi))
			placeholders = strings.TrimSuffix(placeholders, ",")
			args := make([]any, 0, len(sampleHanzi)+1)
			for _, ch := range sampleHanzi {
				args = append(args, ch)
			}
			args = append(args, 320)

			q := fmt.Sprintf(`
				SELECT DISTINCT
					cs.tatoeba_id, cs.chinese_text, cs.pinyin_text,
					cs.translation_pt, cs.translation_en,
					cs.hanzi_chars, cs.char_len, cs.hsk_max_level
				FROM corpus_sentence_hanzi csh
				JOIN corpus_sentences cs ON cs.tatoeba_id = csh.tatoeba_id
				WHERE csh.hanzi_char IN (%s)
				  AND cs.char_len BETWEEN 5 AND 14
				  AND cs.hsk_max_level BETWEEN 1 AND 4
				  AND (cs.translation_pt <> '' OR cs.translation_en <> '')
				ORDER BY RANDOM()
				LIMIT ?
			`, placeholders)
			if err := scanCorpusCandidates(ctx, s.db, q, args, appendCandidate); err != nil {
				return nil, err
			}
		}
	}

	// 3B. Diverse PT-BR corpus pool (HSK 1-4, 5-14 chars)
	if err := scanCorpusCandidates(ctx, s.db, `
		SELECT
			tatoeba_id, chinese_text, pinyin_text,
			translation_pt, translation_en,
			hanzi_chars, char_len, hsk_max_level
		FROM corpus_sentences
		WHERE translation_pt <> ''
		  AND char_len BETWEEN 5 AND 14
		  AND hsk_max_level BETWEEN 1 AND 4
		ORDER BY RANDOM()
		LIMIT 320
	`, nil, appendCandidate); err != nil {
		return nil, err
	}

	// 3C. Broad EN+PT corpus pool across HSK 1-5 (5-14 chars) for high variety & challenge track
	if len(candidates) < limit {
		if err := scanCorpusCandidates(ctx, s.db, `
			SELECT
				tatoeba_id, chinese_text, pinyin_text,
				translation_pt, translation_en,
				hanzi_chars, char_len, hsk_max_level
			FROM corpus_sentences
			WHERE char_len BETWEEN 5 AND 14
			  AND hsk_max_level BETWEEN 1 AND 5
			  AND (translation_pt <> '' OR translation_en <> '')
			ORDER BY RANDOM()
			LIMIT 320
		`, nil, appendCandidate); err != nil {
			return nil, err
		}
	}

	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates, nil
}

func scanCorpusCandidates(
	ctx context.Context,
	db *sql.DB,
	query string,
	args []any,
	emit func(supabase.GameCandidateSentence),
) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("falha ao consultar pool de frases do jogo: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var ex supabase.ExampleSentence
		var charsJSON string
		var cLen, hskMax int
		if err := rows.Scan(
			&ex.TatoebaID, &ex.ChineseText, &ex.PinyinText,
			&ex.TranslationPT, &ex.TranslationEN,
			&charsJSON, &cLen, &hskMax,
		); err != nil {
			return err
		}
		ex.HSKMaxLevel = int16(hskMax)
		emit(supabase.GameCandidateSentence{
			ExampleSentence: ex,
			SentenceKey:     fmt.Sprintf("tat:%d", ex.TatoebaID),
			Source:          "tatoeba",
			HanziChars:      unmarshalStringSlice(charsJSON),
			CharLen:         cLen,
		})
	}
	return rows.Err()
}

func sampleKnownHanzi(known *dictionary.UserKnownSnapshot, maxCount int) []string {
	if known == nil || len(known.Hanzi) == 0 {
		return nil
	}
	all := make([]string, 0, len(known.Hanzi))
	for lit := range known.Hanzi {
		all = append(all, lit)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rng.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	if len(all) > maxCount {
		return all[:maxCount]
	}
	return all
}
