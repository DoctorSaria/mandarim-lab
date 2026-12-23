package localdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

const tutorSchema = `
CREATE TABLE IF NOT EXISTS tutor_config (
	user_id                   TEXT PRIMARY KEY,
	base_url                  TEXT NOT NULL DEFAULT 'https://generativelanguage.googleapis.com',
	api_key                   TEXT NOT NULL DEFAULT '',
	model                     TEXT NOT NULL DEFAULT 'gemini-3.5-flash-lite',
	response_mode             TEXT NOT NULL DEFAULT 'concise',
	pinyin_mode               TEXT NOT NULL DEFAULT 'smart',
	use_srs_context           INTEGER NOT NULL DEFAULT 1,
	allow_example_suggestions INTEGER NOT NULL DEFAULT 1,
	source_device             TEXT NOT NULL DEFAULT 'desktop',
	updated_at                TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tutor_threads (
	id              TEXT PRIMARY KEY,
	user_id         TEXT NOT NULL,
	kind            TEXT NOT NULL DEFAULT 'context',
	title           TEXT NOT NULL DEFAULT '',
	anchor_sentence TEXT NOT NULL DEFAULT '',
	anchor_word     TEXT NOT NULL DEFAULT '',
	anchor_hanzi    TEXT NOT NULL DEFAULT '',
	source_label    TEXT NOT NULL DEFAULT '',
	response_mode   TEXT NOT NULL DEFAULT 'concise',
	pinyin_mode     TEXT NOT NULL DEFAULT 'smart',
	use_srs_context INTEGER NOT NULL DEFAULT 1,
	model_override  TEXT NOT NULL DEFAULT '',
	source_device   TEXT NOT NULL DEFAULT 'desktop',
	created_at      TEXT NOT NULL,
	updated_at      TEXT NOT NULL,
	deleted_at      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_local_tutor_threads_user ON tutor_threads (user_id, deleted_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS tutor_messages (
	id            TEXT PRIMARY KEY,
	thread_id     TEXT NOT NULL,
	user_id       TEXT NOT NULL,
	role          TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
	lens          TEXT NOT NULL DEFAULT 'free_question',
	content       TEXT NOT NULL,
	model         TEXT NOT NULL DEFAULT '',
	meta_json     TEXT NOT NULL DEFAULT '{}',
	is_pinned     INTEGER NOT NULL DEFAULT 0,
	source_device TEXT NOT NULL DEFAULT 'desktop',
	created_at    TEXT NOT NULL,
	updated_at    TEXT NOT NULL,
	deleted_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_local_tutor_messages_thread ON tutor_messages (thread_id, deleted_at, created_at ASC);

CREATE TABLE IF NOT EXISTS user_word_examples (
	id             TEXT PRIMARY KEY,
	user_id        TEXT NOT NULL,
	target_word    TEXT NOT NULL,
	chinese_text   TEXT NOT NULL,
	pinyin_text    TEXT NOT NULL DEFAULT '',
	translation_pt TEXT NOT NULL DEFAULT '',
	source         TEXT NOT NULL DEFAULT 'tutor_ai',
	thread_id      TEXT NOT NULL DEFAULT '',
	source_device  TEXT NOT NULL DEFAULT 'desktop',
	created_at     TEXT NOT NULL,
	updated_at     TEXT NOT NULL,
	deleted_at     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_local_user_word_examples_word ON user_word_examples (user_id, target_word, deleted_at, created_at DESC);
`

// TutorThreadUpdate describes optional partial updates to a Tutor thread.
type TutorThreadUpdate struct {
	Title          *string
	AnchorSentence *string
	AnchorWord     *string
	AnchorHanzi    *string
	SourceLabel    *string
	ResponseMode   *string
	PinyinMode     *string
	UseSRSContext  *bool
	ModelOverride  *string
}

func nullableStringPtr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := s
	return &v
}

func derefStringPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func tutorThreadTitle(kind, anchorWord, anchorHanzi, anchorSentence, explicit string) string {
	if t := strings.TrimSpace(explicit); t != "" {
		return t
	}
	if kind == "chat" {
		return "Nova conversa"
	}
	target := strings.TrimSpace(anchorWord)
	if target == "" {
		target = strings.TrimSpace(anchorHanzi)
	}
	sent := strings.TrimSpace(anchorSentence)
	if sent != "" {
		runes := []rune(sent)
		if len(runes) > 26 {
			sent = string(runes[:26]) + "…"
		}
		if target != "" {
			return fmt.Sprintf("%s · %s", target, sent)
		}
		return sent
	}
	if target != "" {
		return target
	}
	return "Consulta Tutor"
}

func (s *Store) enqueueTutorSyncTx(ctx context.Context, tx *sql.Tx, entityID string, payload supabase.TutorSyncPayload) error {
	return enqueueOutboxTx(ctx, tx, outboxEvent{
		EntityType: "tutor_sync",
		EntityID:   entityID,
		Op:         "upsert",
		Payload:    payload,
	})
}

// GetTutorConfig loads the local synced TutorConfigRecord if present.
func (s *Store) GetTutorConfig(ctx context.Context, userID string) (supabase.TutorConfigRecord, bool, error) {
	var cfg supabase.TutorConfigRecord
	var useSRS, allowEx int
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, base_url, api_key, model, response_mode, pinyin_mode,
		       use_srs_context, allow_example_suggestions, source_device, updated_at
		FROM tutor_config WHERE user_id = ?
	`, userID).Scan(
		&cfg.UserID, &cfg.BaseURL, &cfg.APIKey, &cfg.Model, &cfg.ResponseMode, &cfg.PinyinMode,
		&useSRS, &allowEx, &cfg.SourceDevice, &cfg.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, false, nil
	}
	if err != nil {
		return cfg, false, err
	}
	cfg.UseSRSContext = useSRS != 0
	cfg.AllowExampleSuggestions = allowEx != 0
	return cfg, true, nil
}

// SaveTutorConfig persists desktop Tutor config and enqueues PC-first sync to Supabase.
func (s *Store) SaveTutorConfig(ctx context.Context, userID string, cfg supabase.TutorConfigRecord) (supabase.TutorConfigRecord, error) {
	cfg.SourceDevice = "desktop"
	cfg.UpdatedAt = formatTimeUTC(time.Now().UTC())
	cfg = supabase.NormalizeTutorConfigRecord(userID, cfg)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return cfg, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tutor_config (
			user_id, base_url, api_key, model, response_mode, pinyin_mode,
			use_srs_context, allow_example_suggestions, source_device, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			base_url = excluded.base_url,
			api_key = excluded.api_key,
			model = excluded.model,
			response_mode = excluded.response_mode,
			pinyin_mode = excluded.pinyin_mode,
			use_srs_context = excluded.use_srs_context,
			allow_example_suggestions = excluded.allow_example_suggestions,
			source_device = excluded.source_device,
			updated_at = excluded.updated_at
	`, cfg.UserID, cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.ResponseMode, cfg.PinyinMode,
		boolToInt(cfg.UseSRSContext), boolToInt(cfg.AllowExampleSuggestions), cfg.SourceDevice, cfg.UpdatedAt); err != nil {
		return cfg, err
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, userID, supabase.TutorSyncPayload{Config: &cfg}); err != nil {
		return cfg, err
	}
	if err := tx.Commit(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// ListTutorThreads returns active Tutor threads ordered by most recently updated.
func (s *Store) ListTutorThreads(ctx context.Context, userID, kind string, limit int) ([]supabase.TutorThread, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	k := strings.TrimSpace(kind)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, kind, title, anchor_sentence, anchor_word, anchor_hanzi,
		       source_label, response_mode, pinyin_mode, use_srs_context, model_override,
		       source_device, created_at, updated_at, deleted_at
		FROM tutor_threads
		WHERE user_id = ? AND deleted_at = '' AND (? = '' OR kind = ?)
		ORDER BY updated_at DESC
		LIMIT ?
	`, userID, k, k, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []supabase.TutorThread
	for rows.Next() {
		th, err := scanTutorThread(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, th)
	}
	return out, rows.Err()
}

type scannable interface {
	Scan(dest ...any) error
}

func scanTutorThread(r scannable) (supabase.TutorThread, error) {
	var th supabase.TutorThread
	var useSRS int
	var del string
	err := r.Scan(
		&th.ID, &th.UserID, &th.Kind, &th.Title, &th.AnchorSentence, &th.AnchorWord, &th.AnchorHanzi,
		&th.SourceLabel, &th.ResponseMode, &th.PinyinMode, &useSRS, &th.ModelOverride,
		&th.SourceDevice, &th.CreatedAt, &th.UpdatedAt, &del,
	)
	if err != nil {
		return th, err
	}
	th.UseSRSContext = useSRS != 0
	th.DeletedAt = nullableStringPtr(del)
	return th, nil
}

// GetTutorThread loads an active Tutor thread by ID.
func (s *Store) GetTutorThread(ctx context.Context, userID, id string) (supabase.TutorThread, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, kind, title, anchor_sentence, anchor_word, anchor_hanzi,
		       source_label, response_mode, pinyin_mode, use_srs_context, model_override,
		       source_device, created_at, updated_at, deleted_at
		FROM tutor_threads
		WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, id, userID)
	th, err := scanTutorThread(row)
	if errors.Is(err, sql.ErrNoRows) {
		return th, domain.ErrNotFound
	}
	return th, err
}

// CreateTutorThread creates a new desktop Tutor thread and enqueues PC-first sync.
func (s *Store) CreateTutorThread(ctx context.Context, userID string, init supabase.TutorThread) (supabase.TutorThread, error) {
	now := formatTimeUTC(time.Now().UTC())
	kind := "context"
	if init.Kind == "chat" {
		kind = "chat"
	}
	id := strings.TrimSpace(init.ID)
	if id == "" {
		id = newUUID()
	}
	th := supabase.TutorThread{
		ID:             id,
		UserID:         userID,
		Kind:           kind,
		Title:          tutorThreadTitle(kind, init.AnchorWord, init.AnchorHanzi, init.AnchorSentence, init.Title),
		AnchorSentence: strings.TrimSpace(init.AnchorSentence),
		AnchorWord:     strings.TrimSpace(init.AnchorWord),
		AnchorHanzi:    strings.TrimSpace(init.AnchorHanzi),
		SourceLabel:    strings.TrimSpace(init.SourceLabel),
		ResponseMode:   llm.NormalizeTutorResponseMode(init.ResponseMode),
		PinyinMode:     llm.NormalizeTutorPinyinMode(init.PinyinMode),
		UseSRSContext:  init.UseSRSContext,
		ModelOverride:  strings.TrimSpace(init.ModelOverride),
		SourceDevice:   "desktop",
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return th, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tutor_threads (
			id, user_id, kind, title, anchor_sentence, anchor_word, anchor_hanzi,
			source_label, response_mode, pinyin_mode, use_srs_context, model_override,
			source_device, created_at, updated_at, deleted_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '')
	`, th.ID, th.UserID, th.Kind, th.Title, th.AnchorSentence, th.AnchorWord, th.AnchorHanzi,
		th.SourceLabel, th.ResponseMode, th.PinyinMode, boolToInt(th.UseSRSContext), th.ModelOverride,
		th.SourceDevice, th.CreatedAt, th.UpdatedAt); err != nil {
		return th, err
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, th.ID, supabase.TutorSyncPayload{Threads: []supabase.TutorThread{th}}); err != nil {
		return th, err
	}
	if err := tx.Commit(); err != nil {
		return th, err
	}
	return th, nil
}

// UpdateTutorThread applies partial updates to a Tutor thread and enqueues PC-first sync.
func (s *Store) UpdateTutorThread(ctx context.Context, userID, id string, upd TutorThreadUpdate) (supabase.TutorThread, error) {
	th, err := s.GetTutorThread(ctx, userID, id)
	if err != nil {
		return th, err
	}
	if upd.Title != nil {
		th.Title = strings.TrimSpace(*upd.Title)
	}
	if upd.AnchorSentence != nil {
		th.AnchorSentence = strings.TrimSpace(*upd.AnchorSentence)
	}
	if upd.AnchorWord != nil {
		th.AnchorWord = strings.TrimSpace(*upd.AnchorWord)
	}
	if upd.AnchorHanzi != nil {
		th.AnchorHanzi = strings.TrimSpace(*upd.AnchorHanzi)
	}
	if upd.SourceLabel != nil {
		th.SourceLabel = strings.TrimSpace(*upd.SourceLabel)
	}
	if upd.ResponseMode != nil {
		th.ResponseMode = llm.NormalizeTutorResponseMode(*upd.ResponseMode)
	}
	if upd.PinyinMode != nil {
		th.PinyinMode = llm.NormalizeTutorPinyinMode(*upd.PinyinMode)
	}
	if upd.UseSRSContext != nil {
		th.UseSRSContext = *upd.UseSRSContext
	}
	if upd.ModelOverride != nil {
		th.ModelOverride = strings.TrimSpace(*upd.ModelOverride)
	}
	th.SourceDevice = "desktop"
	th.UpdatedAt = formatTimeUTC(time.Now().UTC())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return th, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE tutor_threads
		SET title = ?, anchor_sentence = ?, anchor_word = ?, anchor_hanzi = ?,
		    source_label = ?, response_mode = ?, pinyin_mode = ?, use_srs_context = ?,
		    model_override = ?, source_device = 'desktop', updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, th.Title, th.AnchorSentence, th.AnchorWord, th.AnchorHanzi,
		th.SourceLabel, th.ResponseMode, th.PinyinMode, boolToInt(th.UseSRSContext),
		th.ModelOverride, th.UpdatedAt, th.ID, userID); err != nil {
		return th, err
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, th.ID, supabase.TutorSyncPayload{Threads: []supabase.TutorThread{th}}); err != nil {
		return th, err
	}
	if err := tx.Commit(); err != nil {
		return th, err
	}
	return th, nil
}

// DeleteTutorThread soft-deletes a Tutor thread (and cascades to its messages locally) with PC-first tombstone.
func (s *Store) DeleteTutorThread(ctx context.Context, userID, id string) error {
	th, err := s.GetTutorThread(ctx, userID, id)
	if err != nil {
		return err
	}
	now := formatTimeUTC(time.Now().UTC())
	th.DeletedAt = &now
	th.UpdatedAt = now
	th.SourceDevice = "desktop"

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE tutor_threads SET deleted_at = ?, updated_at = ?, source_device = 'desktop'
		WHERE id = ? AND user_id = ?
	`, now, now, id, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE tutor_messages SET deleted_at = ?, updated_at = ?, source_device = 'desktop'
		WHERE thread_id = ? AND user_id = ? AND deleted_at = ''
	`, now, now, id, userID); err != nil {
		return err
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, th.ID, supabase.TutorSyncPayload{Threads: []supabase.TutorThread{th}}); err != nil {
		return err
	}
	return tx.Commit()
}

// ListTutorMessages returns active messages for threadID ordered chronologically.
func (s *Store) ListTutorMessages(ctx context.Context, userID, threadID string, limit int) ([]supabase.TutorMessage, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, thread_id, user_id, role, lens, content, model, meta_json,
		       is_pinned, source_device, created_at, updated_at, deleted_at
		FROM tutor_messages
		WHERE thread_id = ? AND user_id = ? AND deleted_at = ''
		ORDER BY created_at ASC
		LIMIT ?
	`, threadID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []supabase.TutorMessage
	for rows.Next() {
		var m supabase.TutorMessage
		var metaStr, del string
		var pinned int
		if err := rows.Scan(
			&m.ID, &m.ThreadID, &m.UserID, &m.Role, &m.Lens, &m.Content, &m.Model, &metaStr,
			&pinned, &m.SourceDevice, &m.CreatedAt, &m.UpdatedAt, &del,
		); err != nil {
			return nil, err
		}
		if strings.TrimSpace(metaStr) == "" {
			metaStr = "{}"
		}
		m.MetaJSON = json.RawMessage(metaStr)
		m.IsPinned = pinned != 0
		m.DeletedAt = nullableStringPtr(del)
		out = append(out, m)
	}
	return out, rows.Err()
}

// AppendTutorMessage appends a message to a Tutor thread, updates thread title/updated_at, and enqueues PC-first sync.
func (s *Store) AppendTutorMessage(ctx context.Context, userID, threadID, role, lens, content, model, metaJSON string) (supabase.TutorMessage, error) {
	th, err := s.GetTutorThread(ctx, userID, threadID)
	if err != nil {
		return supabase.TutorMessage{}, err
	}
	now := formatTimeUTC(time.Now().UTC())
	if strings.TrimSpace(metaJSON) == "" {
		metaJSON = "{}"
	}
	if role != "assistant" {
		role = "user"
	}
	m := supabase.TutorMessage{
		ID:           newUUID(),
		ThreadID:     threadID,
		UserID:       userID,
		Role:         role,
		Lens:         string(llm.NormalizeTutorLens(lens)),
		Content:      content,
		Model:        strings.TrimSpace(model),
		MetaJSON:     json.RawMessage(metaJSON),
		SourceDevice: "desktop",
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if role == "user" && (th.Title == "" || th.Title == "Nova conversa") {
		clean := strings.Join(strings.Fields(content), " ")
		if utf8.RuneCountInString(clean) > 44 {
			clean = string([]rune(clean)[:44]) + "…"
		}
		if clean != "" {
			th.Title = clean
		}
	}
	th.UpdatedAt = now
	th.SourceDevice = "desktop"

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return m, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tutor_messages (
			id, thread_id, user_id, role, lens, content, model, meta_json,
			is_pinned, source_device, created_at, updated_at, deleted_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 'desktop', ?, ?, '')
	`, m.ID, m.ThreadID, m.UserID, m.Role, m.Lens, m.Content, m.Model, metaJSON, m.CreatedAt, m.UpdatedAt); err != nil {
		return m, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE tutor_threads SET title = ?, updated_at = ?, source_device = 'desktop'
		WHERE id = ? AND user_id = ?
	`, th.Title, th.UpdatedAt, th.ID, userID); err != nil {
		return m, err
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, m.ID, supabase.TutorSyncPayload{
		Threads:  []supabase.TutorThread{th},
		Messages: []supabase.TutorMessage{m},
	}); err != nil {
		return m, err
	}
	if err := tx.Commit(); err != nil {
		return m, err
	}
	return m, nil
}

// DeleteLastTutorAssistantMessage soft-deletes the most recent assistant message in threadID for regeneration.
func (s *Store) DeleteLastTutorAssistantMessage(ctx context.Context, userID, threadID string) (bool, error) {
	var msgID string
	err := s.db.QueryRowContext(ctx, `
		SELECT id FROM tutor_messages
		WHERE thread_id = ? AND user_id = ? AND deleted_at = ''
		ORDER BY created_at DESC LIMIT 1
	`, threadID, userID).Scan(&msgID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var role, lens, content, model, metaStr, createdAt string
	var pinned int
	if err := s.db.QueryRowContext(ctx, `
		SELECT role, lens, content, model, meta_json, is_pinned, created_at
		FROM tutor_messages WHERE id = ? AND user_id = ?
	`, msgID, userID).Scan(&role, &lens, &content, &model, &metaStr, &pinned, &createdAt); err != nil {
		return false, err
	}
	if role != "assistant" {
		return false, nil
	}
	now := formatTimeUTC(time.Now().UTC())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		UPDATE tutor_messages SET deleted_at = ?, updated_at = ?, source_device = 'desktop'
		WHERE id = ? AND user_id = ?
	`, now, now, msgID, userID); err != nil {
		return false, err
	}
	m := supabase.TutorMessage{
		ID: msgID, ThreadID: threadID, UserID: userID, Role: role, Lens: lens,
		Content: content, Model: model, MetaJSON: json.RawMessage(metaStr),
		IsPinned: pinned != 0, SourceDevice: "desktop", CreatedAt: createdAt, UpdatedAt: now, DeletedAt: &now,
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, msgID, supabase.TutorSyncPayload{Messages: []supabase.TutorMessage{m}}); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ListUserWordExamples lists active saved examples (AI-suggested or manual) for targetWord.
func (s *Store) ListUserWordExamples(ctx context.Context, userID, targetWord string) ([]supabase.UserWordExample, error) {
	w := strings.TrimSpace(targetWord)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, target_word, chinese_text, pinyin_text, translation_pt,
		       source, thread_id, source_device, created_at, updated_at, deleted_at
		FROM user_word_examples
		WHERE user_id = ? AND deleted_at = '' AND (? = '' OR target_word = ?)
		ORDER BY created_at DESC
		LIMIT 50
	`, userID, w, w)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []supabase.UserWordExample
	for rows.Next() {
		var ex supabase.UserWordExample
		var tid, del string
		if err := rows.Scan(
			&ex.ID, &ex.UserID, &ex.TargetWord, &ex.ChineseText, &ex.PinyinText, &ex.TranslationPT,
			&ex.Source, &tid, &ex.SourceDevice, &ex.CreatedAt, &ex.UpdatedAt, &del,
		); err != nil {
			return nil, err
		}
		ex.ThreadID = nullableStringPtr(tid)
		ex.DeletedAt = nullableStringPtr(del)
		out = append(out, ex)
	}
	return out, rows.Err()
}

// SaveUserWordExample persists a user-approved example sentence and enqueues PC-first sync.
func (s *Store) SaveUserWordExample(ctx context.Context, userID string, ex supabase.UserWordExample) (supabase.UserWordExample, error) {
	ex.SourceDevice = "desktop"
	ex, err := supabase.ValidateUserWordExample(userID, ex)
	if err != nil {
		return ex, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ex, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_word_examples (
			id, user_id, target_word, chinese_text, pinyin_text, translation_pt,
			source, thread_id, source_device, created_at, updated_at, deleted_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'desktop', ?, ?, '')
		ON CONFLICT(id) DO UPDATE SET
			target_word = excluded.target_word,
			chinese_text = excluded.chinese_text,
			pinyin_text = excluded.pinyin_text,
			translation_pt = excluded.translation_pt,
			source = excluded.source,
			thread_id = excluded.thread_id,
			source_device = 'desktop',
			updated_at = excluded.updated_at,
			deleted_at = ''
	`, ex.ID, ex.UserID, ex.TargetWord, ex.ChineseText, ex.PinyinText, ex.TranslationPT,
		ex.Source, derefStringPtr(ex.ThreadID), ex.CreatedAt, ex.UpdatedAt); err != nil {
		return ex, err
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, ex.ID, supabase.TutorSyncPayload{WordExamples: []supabase.UserWordExample{ex}}); err != nil {
		return ex, err
	}
	if err := tx.Commit(); err != nil {
		return ex, err
	}
	return ex, nil
}

// DeleteUserWordExample soft-deletes a saved example sentence with PC-first tombstone.
func (s *Store) DeleteUserWordExample(ctx context.Context, userID, id string) error {
	var ex supabase.UserWordExample
	var tid string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, target_word, chinese_text, pinyin_text, translation_pt,
		       source, thread_id, created_at
		FROM user_word_examples WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, id, userID).Scan(&ex.ID, &ex.UserID, &ex.TargetWord, &ex.ChineseText, &ex.PinyinText, &ex.TranslationPT, &ex.Source, &tid, &ex.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	now := formatTimeUTC(time.Now().UTC())
	ex.ThreadID = nullableStringPtr(tid)
	ex.SourceDevice = "desktop"
	ex.UpdatedAt = now
	ex.DeletedAt = &now

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE user_word_examples SET deleted_at = ?, updated_at = ?, source_device = 'desktop'
		WHERE id = ? AND user_id = ?
	`, now, now, id, userID); err != nil {
		return err
	}
	if err := s.enqueueTutorSyncTx(ctx, tx, id, supabase.TutorSyncPayload{WordExamples: []supabase.UserWordExample{ex}}); err != nil {
		return err
	}
	return tx.Commit()
}

// pullTutorState merges remote Tutor records into SQLite using PC-first rules:
// - Desktop records are never overwritten by mobile/extension records.
// - New mobile/extension messages appended to active threads ARE preserved locally.
// - New mobile/extension threads and word examples ARE imported locally.
func (s *Store) pullTutorState(ctx context.Context, userID string, remote supabase.TutorSyncPayload) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("falha ao iniciar espelhamento do Tutor: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if remote.Config != nil && remote.Config.APIKey != "" {
		var localSrc, localUpdated string
		err := tx.QueryRowContext(ctx, `SELECT source_device, updated_at FROM tutor_config WHERE user_id = ?`, userID).Scan(&localSrc, &localUpdated)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && localSrc != "desktop" && remote.Config.UpdatedAt >= localUpdated) {
			cfg := supabase.NormalizeTutorConfigRecord(userID, *remote.Config)
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO tutor_config (
					user_id, base_url, api_key, model, response_mode, pinyin_mode,
					use_srs_context, allow_example_suggestions, source_device, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(user_id) DO UPDATE SET
					base_url = excluded.base_url,
					api_key = excluded.api_key,
					model = excluded.model,
					response_mode = excluded.response_mode,
					pinyin_mode = excluded.pinyin_mode,
					use_srs_context = excluded.use_srs_context,
					allow_example_suggestions = excluded.allow_example_suggestions,
					source_device = excluded.source_device,
					updated_at = excluded.updated_at
			`, cfg.UserID, cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.ResponseMode, cfg.PinyinMode,
				boolToInt(cfg.UseSRSContext), boolToInt(cfg.AllowExampleSuggestions), cfg.SourceDevice, cfg.UpdatedAt); err != nil {
				return err
			}
		}
	}

	for _, th := range remote.Threads {
		var localSrc, localUpdated, localDel string
		err := tx.QueryRowContext(ctx, `SELECT source_device, updated_at, deleted_at FROM tutor_threads WHERE id = ?`, th.ID).Scan(&localSrc, &localUpdated, &localDel)
		allowUpdate := errors.Is(err, sql.ErrNoRows) || (err == nil && (th.SourceDevice == "desktop" && th.UpdatedAt > localUpdated || (localSrc != "desktop" && localDel == "" && th.UpdatedAt >= localUpdated)))
		if !allowUpdate {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO tutor_threads (
				id, user_id, kind, title, anchor_sentence, anchor_word, anchor_hanzi,
				source_label, response_mode, pinyin_mode, use_srs_context, model_override,
				source_device, created_at, updated_at, deleted_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				kind = excluded.kind,
				title = excluded.title,
				anchor_sentence = excluded.anchor_sentence,
				anchor_word = excluded.anchor_word,
				anchor_hanzi = excluded.anchor_hanzi,
				source_label = excluded.source_label,
				response_mode = excluded.response_mode,
				pinyin_mode = excluded.pinyin_mode,
				use_srs_context = excluded.use_srs_context,
				model_override = excluded.model_override,
				source_device = excluded.source_device,
				updated_at = excluded.updated_at,
				deleted_at = excluded.deleted_at
		`, th.ID, userID, th.Kind, th.Title, th.AnchorSentence, th.AnchorWord, th.AnchorHanzi,
			th.SourceLabel, th.ResponseMode, th.PinyinMode, boolToInt(th.UseSRSContext), th.ModelOverride,
			th.SourceDevice, th.CreatedAt, th.UpdatedAt, derefStringPtr(th.DeletedAt)); err != nil {
			return err
		}
	}

	for _, m := range remote.Messages {
		// Only append/update messages belonging to threads that exist locally and are not deleted on PC.
		var threadDel string
		if err := tx.QueryRowContext(ctx, `SELECT deleted_at FROM tutor_threads WHERE id = ? AND user_id = ?`, m.ThreadID, userID).Scan(&threadDel); err != nil || threadDel != "" {
			continue
		}
		var localSrc, localUpdated string
		err := tx.QueryRowContext(ctx, `SELECT source_device, updated_at FROM tutor_messages WHERE id = ?`, m.ID).Scan(&localSrc, &localUpdated)
		allowUpdate := errors.Is(err, sql.ErrNoRows) || (err == nil && (m.SourceDevice == "desktop" && m.UpdatedAt > localUpdated || (localSrc != "desktop" && m.UpdatedAt >= localUpdated)))
		if !allowUpdate {
			continue
		}
		metaStr := string(m.MetaJSON)
		if strings.TrimSpace(metaStr) == "" {
			metaStr = "{}"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO tutor_messages (
				id, thread_id, user_id, role, lens, content, model, meta_json,
				is_pinned, source_device, created_at, updated_at, deleted_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				role = excluded.role,
				lens = excluded.lens,
				content = excluded.content,
				model = excluded.model,
				meta_json = excluded.meta_json,
				is_pinned = excluded.is_pinned,
				source_device = excluded.source_device,
				updated_at = excluded.updated_at,
				deleted_at = excluded.deleted_at
		`, m.ID, m.ThreadID, userID, m.Role, m.Lens, m.Content, m.Model, metaStr,
			boolToInt(m.IsPinned), m.SourceDevice, m.CreatedAt, m.UpdatedAt, derefStringPtr(m.DeletedAt)); err != nil {
			return err
		}
	}

	for _, ex := range remote.WordExamples {
		var localSrc, localUpdated, localDel string
		err := tx.QueryRowContext(ctx, `SELECT source_device, updated_at, deleted_at FROM user_word_examples WHERE id = ?`, ex.ID).Scan(&localSrc, &localUpdated, &localDel)
		allowUpdate := errors.Is(err, sql.ErrNoRows) || (err == nil && (ex.SourceDevice == "desktop" && ex.UpdatedAt > localUpdated || (localSrc != "desktop" && localDel == "" && ex.UpdatedAt >= localUpdated)))
		if !allowUpdate {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO user_word_examples (
				id, user_id, target_word, chinese_text, pinyin_text, translation_pt,
				source, thread_id, source_device, created_at, updated_at, deleted_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				target_word = excluded.target_word,
				chinese_text = excluded.chinese_text,
				pinyin_text = excluded.pinyin_text,
				translation_pt = excluded.translation_pt,
				source = excluded.source,
				thread_id = excluded.thread_id,
				source_device = excluded.source_device,
				updated_at = excluded.updated_at,
				deleted_at = excluded.deleted_at
		`, ex.ID, userID, ex.TargetWord, ex.ChineseText, ex.PinyinText, ex.TranslationPT,
			ex.Source, derefStringPtr(ex.ThreadID), ex.SourceDevice, ex.CreatedAt, ex.UpdatedAt, derefStringPtr(ex.DeletedAt)); err != nil {
			return err
		}
	}

	return tx.Commit()
}
