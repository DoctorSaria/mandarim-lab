package localdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/grammar"
	"github.com/rubuska/mandarim-lab/internal/media"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

const learningTimeLayout = "2006-01-02T15:04:05.000Z"

const learningSchema = `CREATE TABLE IF NOT EXISTS learning_items (
	user_id TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('reader_text', 'custom_sentence', 'game_progress', 'grammar_lesson', 'grammar_progress', 'media_track')),
	item_id TEXT NOT NULL,
	revision TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	deleted INTEGER NOT NULL CHECK (deleted IN (0, 1)),
	data TEXT NOT NULL CHECK (json_valid(data)),
	PRIMARY KEY (user_id, kind, item_id)
);`

func (s *Store) upgradeLearningItemsSchema(ctx context.Context) error {
	var sqlDef string
	err := s.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'learning_items'`).Scan(&sqlDef)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return err
	}
	if strings.Contains(sqlDef, "media_track") {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar upgrade learning_items: %w", err)
	}
	defer tx.Rollback()
	stmts := []string{
		`CREATE TABLE learning_items_new (
			user_id TEXT NOT NULL,
			kind TEXT NOT NULL CHECK (kind IN ('reader_text', 'custom_sentence', 'game_progress', 'grammar_lesson', 'grammar_progress', 'media_track')),
			item_id TEXT NOT NULL,
			revision TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			deleted INTEGER NOT NULL CHECK (deleted IN (0, 1)),
			data TEXT NOT NULL CHECK (json_valid(data)),
			PRIMARY KEY (user_id, kind, item_id)
		);`,
		`INSERT INTO learning_items_new (user_id, kind, item_id, revision, updated_at, deleted, data)
		 SELECT user_id, kind, item_id, revision, updated_at, deleted, data FROM learning_items;`,
		`DROP TABLE learning_items;`,
		`ALTER TABLE learning_items_new RENAME TO learning_items;`,
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("upgrade learning_items falhou: %w", err)
		}
	}
	return tx.Commit()
}

// ListGrammarLessons returns all non-deleted user/Gemini-created grammar lessons.
func (s *Store) ListGrammarLessons(ctx context.Context, userID string) ([]grammar.Lesson, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT item_id, data, updated_at
		FROM learning_items
		WHERE user_id = ? AND kind = ? AND deleted = 0
		ORDER BY updated_at DESC
	`, userID, supabase.LearningGrammarLesson)
	if err != nil {
		return nil, fmt.Errorf("listar aulas de gramática: %w", err)
	}
	defer rows.Close()
	var out []grammar.Lesson
	for rows.Next() {
		var id, raw, updated string
		if err := rows.Scan(&id, &raw, &updated); err != nil {
			return nil, err
		}
		var l grammar.Lesson
		if err := json.Unmarshal([]byte(raw), &l); err != nil {
			continue
		}
		l = grammar.SanitizeCustomLesson(l, id)
		if l.CreatedAt == "" {
			l.CreatedAt = updated
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SaveGrammarLesson persists a user/Gemini-created lesson in learning_items and queues sync.
func (s *Store) SaveGrammarLesson(ctx context.Context, userID string, lesson grammar.Lesson) (grammar.Lesson, error) {
	lesson = grammar.SanitizeCustomLesson(lesson, newUUID())
	raw, err := json.Marshal(lesson)
	if err != nil {
		return lesson, fmt.Errorf("serializar aula de gramática: %w", err)
	}
	item := supabase.LearningItem{
		UserID: userID,
		Kind:   supabase.LearningGrammarLesson,
		ID:     lesson.ID,
		Data:   raw,
	}
	if _, err := s.saveLearningItem(ctx, item); err != nil {
		return lesson, err
	}
	return lesson, nil
}

// DeleteGrammarLesson soft-deletes a custom/AI grammar lesson and queues sync.
func (s *Store) DeleteGrammarLesson(ctx context.Context, userID, id string) error {
	_, err := s.saveLearningItem(ctx, supabase.LearningItem{
		UserID:  userID,
		Kind:    supabase.LearningGrammarLesson,
		ID:      id,
		Deleted: true,
		Data:    json.RawMessage(`{}`),
	})
	return err
}

// ListGrammarProgress returns per-lesson mastery state from learning_items.
func (s *Store) ListGrammarProgress(ctx context.Context, userID string) (map[string]grammar.Progress, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT item_id, data
		FROM learning_items
		WHERE user_id = ? AND kind = ? AND deleted = 0
	`, userID, supabase.LearningGrammarProgress)
	if err != nil {
		return nil, fmt.Errorf("listar progresso de gramática: %w", err)
	}
	defer rows.Close()
	out := make(map[string]grammar.Progress)
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var p grammar.Progress
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			continue
		}
		p.Status = grammar.NormalizeStatus(p.Status)
		out[id] = p
	}
	return out, rows.Err()
}

// SaveGrammarProgress persists status/quiz_passed for a lesson and queues sync.
func (s *Store) SaveGrammarProgress(ctx context.Context, userID, lessonID string, p grammar.Progress) error {
	p.Status = grammar.NormalizeStatus(p.Status)
	p.UpdatedAt = time.Now().UTC().Format(learningTimeLayout)
	raw, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("serializar progresso de gramática: %w", err)
	}
	_, err = s.saveLearningItem(ctx, supabase.LearningItem{
		UserID: userID,
		Kind:   supabase.LearningGrammarProgress,
		ID:     lessonID,
		Data:   raw,
	})
	return err
}

// ListMediaTracks returns all saved translated songs/videos ordered by most recently updated.
func (s *Store) ListMediaTracks(ctx context.Context, userID string) ([]media.Track, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT item_id, data, updated_at
		FROM learning_items
		WHERE user_id = ? AND kind = ? AND deleted = 0
		ORDER BY updated_at DESC
	`, userID, supabase.LearningMediaTrack)
	if err != nil {
		return nil, fmt.Errorf("listar faixas de mídia: %w", err)
	}
	defer rows.Close()
	var out []media.Track
	for rows.Next() {
		var id, raw, updated string
		if err := rows.Scan(&id, &raw, &updated); err != nil {
			return nil, err
		}
		var t media.Track
		if err := json.Unmarshal([]byte(raw), &t); err != nil {
			continue
		}
		if t.TrackKey == "" {
			t.TrackKey = id
		}
		t.UpdatedAt = updated
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetMediaTrack retrieves a single saved translated song/video by normalized trackKey.
func (s *Store) GetMediaTrack(ctx context.Context, userID, trackKey string) (media.Track, bool, error) {
	var raw, updated string
	err := s.db.QueryRowContext(ctx, `
		SELECT data, updated_at
		FROM learning_items
		WHERE user_id = ? AND kind = ? AND item_id = ? AND deleted = 0
	`, userID, supabase.LearningMediaTrack, trackKey).Scan(&raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return media.Track{}, false, nil
	}
	if err != nil {
		return media.Track{}, false, fmt.Errorf("buscar faixa de mídia %s: %w", trackKey, err)
	}
	var t media.Track
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return media.Track{}, false, fmt.Errorf("ler faixa de mídia %s: %w", trackKey, err)
	}
	if t.TrackKey == "" {
		t.TrackKey = trackKey
	}
	t.UpdatedAt = updated
	return t, true, nil
}

// SaveMediaTrack upserts (and revives if previously soft-deleted) a translated song/video and queues sync.
func (s *Store) SaveMediaTrack(ctx context.Context, userID string, track media.Track) (media.Track, error) {
	clean, err := media.SanitizeTrack(track)
	if err != nil {
		return clean, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	clean.UpdatedAt = time.Now().UTC().Format(learningTimeLayout)
	raw, err := json.Marshal(clean)
	if err != nil {
		return clean, fmt.Errorf("serializar faixa de mídia: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return clean, fmt.Errorf("iniciar gravação de mídia: %w", err)
	}
	defer tx.Rollback()
	var prevUpdated string
	err = tx.QueryRowContext(ctx, `
		SELECT updated_at FROM learning_items WHERE user_id = ? AND kind = ? AND item_id = ?
	`, userID, supabase.LearningMediaTrack, clean.TrackKey).Scan(&prevUpdated)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return clean, fmt.Errorf("consultar versão anterior da mídia: %w", err)
	}
	item := supabase.LearningItem{
		UserID:    userID,
		Kind:      supabase.LearningMediaTrack,
		ID:        clean.TrackKey,
		Revision:  newUUID(),
		UpdatedAt: time.Now().UTC().Truncate(time.Millisecond),
		Deleted:   false,
		Data:      raw,
	}.PutAfter(parseTimeUTC(prevUpdated))
	if err := queueLearningItem(ctx, tx, item); err != nil {
		return clean, err
	}
	if err := tx.Commit(); err != nil {
		return clean, fmt.Errorf("confirmar gravação de mídia: %w", err)
	}
	clean.UpdatedAt = item.UpdatedAt.Format(learningTimeLayout)
	return clean, nil
}

// DeleteMediaTrack soft-deletes a translated song/video and queues sync.
func (s *Store) DeleteMediaTrack(ctx context.Context, userID, trackKey string) error {
	_, err := s.saveLearningItem(ctx, supabase.NewLearningDeletion(userID, supabase.LearningMediaTrack, trackKey))
	return err
}

func (s *Store) importLegacyLearning(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("falha ao iniciar importação da biblioteca: %w", err)
	}
	defer tx.Rollback() // Uma transação confirmada já está encerrada.
	replica := newUUID()
	err = tx.QueryRowContext(ctx, `
		INSERT INTO sync_meta (key, value) VALUES ('learning_replica', ?)
		ON CONFLICT (key) DO NOTHING RETURNING value
	`, replica).Scan(&replica)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // A biblioteca e o marcador são gravados juntos.
	}
	if err != nil {
		return fmt.Errorf("falha ao registrar dispositivo da biblioteca: %w", err)
	}

	// The old tables remain readable by older desktops. New versions never
	// write to them. Each existing row is seeded only once.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO learning_items (user_id, kind, item_id, revision, updated_at, deleted, data)
		SELECT user_id, 'reader_text', id, ?,
		       COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ', updated_at), '1970-01-01T00:00:00.000Z'), 0,
		       json_object('title', title, 'content', content)
		FROM reader_texts
		UNION ALL
		SELECT user_id, 'custom_sentence', id, ?,
		       COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ', created_at), '1970-01-01T00:00:00.000Z'), 0,
		       json_object('chinese_text', chinese_text, 'pinyin_text', pinyin_text,
		                   'translation_pt', translation_pt, 'source_note', source_note)
		FROM custom_game_sentences
		UNION ALL
		SELECT user_id, 'game_progress', ? || '/' || sentence_key, ?,
		       COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ', last_seen_at), '1970-01-01T00:00:00.000Z'), 0,
		       json_object('sentence_key', sentence_key, 'seen_count', seen_count, 'pass_count', pass_count,
		                   'fail_count', fail_count, 'mastery_tier', mastery_tier)
		FROM game_sentence_progress
	`, replica, replica, replica, replica)
	if err != nil {
		return fmt.Errorf("falha ao importar biblioteca local: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO sync_outbox (entity_type, entity_id, op, payload_json, created_at)
		SELECT 'learning_item', item_id, 'upsert', json_object(
		    'user_id', user_id, 'kind', kind, 'item_id', item_id, 'revision', revision,
		    'updated_at', updated_at, 'deleted', json('false'), 'data', json(data)), ?
		FROM learning_items
	`, time.Now().UTC().Format(learningTimeLayout))
	if err != nil {
		return fmt.Errorf("falha ao enfileirar biblioteca importada: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("falha ao confirmar a importação da biblioteca: %w", err)
	}
	return nil
}

func (s *Store) listLearningItems(ctx context.Context, userID string) (supabase.LearningItems, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT kind, item_id, revision, updated_at, deleted, data
		FROM learning_items WHERE user_id = ? ORDER BY kind, item_id
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao abrir biblioteca local: %w", err)
	}
	defer rows.Close()
	var items supabase.LearningItems
	for rows.Next() {
		item := supabase.LearningItem{UserID: userID}
		var updated, data string
		if err := rows.Scan(&item.Kind, &item.ID, &item.Revision, &updated, &item.Deleted, &data); err != nil {
			return nil, fmt.Errorf("falha ao ler biblioteca local: %w", err)
		}
		item.UpdatedAt = parseTimeUTC(updated)
		item.Data = json.RawMessage(data)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("falha ao percorrer biblioteca local: %w", err)
	}
	return items, nil
}

func storeLearningItem(ctx context.Context, tx *sql.Tx, item supabase.LearningItem) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO learning_items (user_id, kind, item_id, revision, updated_at, deleted, data)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, kind, item_id) DO UPDATE SET
			revision = excluded.revision, updated_at = excluded.updated_at,
			deleted = excluded.deleted, data = excluded.data
		WHERE (learning_items.updated_at, learning_items.deleted, learning_items.revision)
			< (excluded.updated_at, excluded.deleted, excluded.revision)
	`, item.UserID, item.Kind, item.ID, item.Revision, item.UpdatedAt.UTC().Format(learningTimeLayout), item.Deleted, string(item.Data))
	if err != nil {
		return fmt.Errorf("falha ao espelhar %s %s: %w", item.Kind, item.ID, err)
	}
	return nil
}

func queueLearningItem(ctx context.Context, tx *sql.Tx, item supabase.LearningItem) error {
	if err := storeLearningItem(ctx, tx, item); err != nil {
		return err
	}
	return enqueueOutboxTx(ctx, tx, outboxEvent{EntityType: "learning_item", EntityID: item.ID, Op: "upsert", Payload: item})
}

func (s *Store) saveLearningItem(ctx context.Context, item supabase.LearningItem) (supabase.LearningItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return item, fmt.Errorf("falha ao iniciar gravação da biblioteca: %w", err)
	}
	defer tx.Rollback() // A conclusão bem-sucedida já encerra a transação.
	var updated string
	var deleted bool
	err = tx.QueryRowContext(ctx, `
		SELECT updated_at, deleted FROM learning_items WHERE user_id = ? AND kind = ? AND item_id = ?
	`, item.UserID, item.Kind, item.ID).Scan(&updated, &deleted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return item, fmt.Errorf("falha ao consultar a versão local: %w", err)
	}
	if deleted || (item.Deleted && errors.Is(err, sql.ErrNoRows)) {
		return item, domain.ErrNotFound
	}
	item = item.PutAfter(parseTimeUTC(updated))
	if err := queueLearningItem(ctx, tx, item); err != nil {
		return item, err
	}
	if err := tx.Commit(); err != nil {
		return item, fmt.Errorf("falha ao confirmar a gravação da biblioteca: %w", err)
	}
	return item, nil
}

func (s *Store) pullLearningItems(ctx context.Context, items supabase.LearningItems) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("falha ao iniciar espelhamento da biblioteca: %w", err)
	}
	defer tx.Rollback() // Se houve commit, a transação já terminou.
	for _, item := range items {
		if err := storeLearningItem(ctx, tx, item); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("falha ao confirmar espelhamento da biblioteca: %w", err)
	}
	return nil
}
