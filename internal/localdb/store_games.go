package localdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// GetGameProgressSummary aggregates attempts across all synchronized devices.
func (s *Store) GetGameProgressSummary(ctx context.Context, userID string) (supabase.GameProgressSummary, error) {
	items, err := s.listLearningItems(ctx, userID)
	if err != nil {
		return supabase.GameProgressSummary{}, err
	}
	_, summary, err := items.Progress()
	return summary, err
}

func (s *Store) RecordGameSentenceResult(ctx context.Context, userID, sentenceKey, challenge string, correct bool) (supabase.GameProgressSummary, error) {
	key := strings.TrimSpace(sentenceKey)
	if userID == "" || key == "" {
		return s.GetGameProgressSummary(ctx, userID)
	}
	if utf8.RuneCountInString(key) > 150 {
		return supabase.GameProgressSummary{}, fmt.Errorf("%w: chave de frase muito longa", domain.ErrInvalidInput)
	}
	if err := s.recordGameResult(ctx, userID, key, challenge, correct); err != nil {
		return supabase.GameProgressSummary{}, err
	}
	return s.GetGameProgressSummary(ctx, userID)
}

func (s *Store) recordGameResult(ctx context.Context, userID, key, challenge string, correct bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("falha ao iniciar revisão da frase: %w", err)
	}
	defer tx.Rollback() // O commit bem-sucedido encerra a transação.
	var replica string
	if err := tx.QueryRowContext(ctx, "SELECT value FROM sync_meta WHERE key = 'learning_replica'").Scan(&replica); err != nil {
		return fmt.Errorf("falha ao identificar dispositivo de estudo: %w", err)
	}
	data := supabase.GameProgressData{SentenceKey: key}
	var updated, raw string
	err = tx.QueryRowContext(ctx, `
		SELECT updated_at, data FROM learning_items
		WHERE user_id = ? AND kind = 'game_progress' AND item_id = ?
	`, userID, replica+"/"+key).Scan(&updated, &raw)
	switch {
	case err == nil:
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			return fmt.Errorf("falha ao ler progresso do dispositivo: %w", err)
		}
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("falha ao consultar progresso do dispositivo: %w", err)
	}
	data.AddResult(challenge, correct)
	item, err := supabase.NewGameProgressItem(userID, replica, data)
	if err != nil {
		return err
	}
	if err := queueLearningItem(ctx, tx, item.PutAfter(parseTimeUTC(updated))); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("falha ao gravar progresso do dispositivo: %w", err)
	}
	return nil
}

func (s *Store) ListCustomGameSentences(ctx context.Context, userID string, limit int) ([]supabase.CustomGameSentence, error) {
	items, err := s.listLearningItems(ctx, userID)
	if err != nil {
		return nil, err
	}
	return items.CustomSentences(limit)
}

func (s *Store) AddCustomGameSentence(ctx context.Context, userID, chineseText, pinyinText, translationPT, sourceNote string) (supabase.CustomGameSentence, error) {
	item, err := supabase.NewCustomSentenceItem(userID, chineseText, pinyinText, translationPT, sourceNote)
	if err != nil {
		return supabase.CustomGameSentence{}, err
	}
	item, err = s.saveLearningItem(ctx, item)
	if err != nil {
		return supabase.CustomGameSentence{}, err
	}
	return item.CustomSentence()
}

func (s *Store) DeleteCustomGameSentence(ctx context.Context, userID, id string) error {
	_, err := s.saveLearningItem(ctx, supabase.NewLearningDeletion(userID, supabase.LearningCustomSentence, strings.TrimSpace(id)))
	return err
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

	items, err := s.listLearningItems(ctx, userID)
	if err != nil {
		return nil, err
	}
	progressByKey, _, err := items.Progress()
	if err != nil {
		return nil, err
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
	customList, err := items.CustomSentences(100)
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
