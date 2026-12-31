// Package localdb implements an offline-first SQLite storage engine and bidirectional Supabase sync worker.
package localdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps a local WAL-mode SQLite database for instant offline reads/writes and outbox queuing.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens (or initializes) a local SQLite database with WAL mode and safe concurrency settings.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	if strings.TrimSpace(dbPath) == "" {
		dbPath = filepath.Join("data/local", "mandarim.db")
	}
	if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("falha ao criar diretório %s: %w", dir, err)
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("falha ao abrir SQLite local %s: %w", dbPath, err)
	}
	// Single writer connection prevents SQLITE_BUSY under concurrent Go goroutines + -race tests.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA temp_store = MEMORY;",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("falha ao aplicar pragma SQLite (%s): %w", p, err)
		}
	}

	s := &Store{db: db, path: dbPath}
	if err := s.initSchema(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Path returns the filesystem path of the local SQLite database.
func (s *Store) Path() string {
	return s.path
}

// DB exposes the raw *sql.DB handle for diagnostics or tests.
func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) initSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS hanzi (
			literal             TEXT PRIMARY KEY,
			traditional         TEXT NOT NULL DEFAULT '',
			pinyin_readings     TEXT NOT NULL DEFAULT '[]',
			zhuyin_readings     TEXT NOT NULL DEFAULT '[]',
			meanings_en         TEXT NOT NULL DEFAULT '[]',
			meanings_pt         TEXT NOT NULL DEFAULT '[]',
			pos_tags            TEXT NOT NULL DEFAULT '[]',
			radical             TEXT NOT NULL DEFAULT '',
			stroke_count        INTEGER NOT NULL DEFAULT 0,
			decomposition       TEXT NOT NULL DEFAULT '',
			etymology           TEXT NOT NULL DEFAULT '',
			strokes_svg         TEXT NOT NULL DEFAULT '',
			audio_storage_key   TEXT NOT NULL DEFAULT '',
			hsk_level_min       INTEGER NOT NULL DEFAULT 0,
			frequency_rank      INTEGER NOT NULL DEFAULT 0,
			is_standalone_word  INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_hanzi_hsk ON hanzi (hsk_level_min);`,
		`CREATE INDEX IF NOT EXISTS idx_local_hanzi_rad ON hanzi (radical);`,

		`CREATE TABLE IF NOT EXISTS vocab_items (
			id                  TEXT PRIMARY KEY,
			simplified          TEXT NOT NULL,
			traditional         TEXT NOT NULL,
			pinyin              TEXT NOT NULL,
			pinyin_numbered     TEXT NOT NULL DEFAULT '',
			zhuyin              TEXT NOT NULL DEFAULT '',
			pos_tags            TEXT NOT NULL DEFAULT '[]',
			meanings_en         TEXT NOT NULL DEFAULT '[]',
			meanings_pt         TEXT NOT NULL DEFAULT '[]',
			hsk_level_min       INTEGER NOT NULL DEFAULT 0,
			hsk_levels          TEXT NOT NULL DEFAULT '[]',
			audio_storage_key   TEXT NOT NULL DEFAULT '',
			audio_original_name TEXT NOT NULL DEFAULT '',
			UNIQUE (simplified, traditional, pinyin)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_vocab_simp ON vocab_items (simplified);`,
		`CREATE INDEX IF NOT EXISTS idx_local_vocab_hsk ON vocab_items (hsk_level_min);`,

		`CREATE TABLE IF NOT EXISTS vocab_hanzi_map (
			vocab_id    TEXT NOT NULL,
			position    INTEGER NOT NULL,
			hanzi_char  TEXT NOT NULL,
			PRIMARY KEY (vocab_id, position)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_vhm_char ON vocab_hanzi_map (hanzi_char);`,

		`CREATE TABLE IF NOT EXISTS hsk_syllabus_entries (
			id           INTEGER PRIMARY KEY,
			vocab_id     TEXT NOT NULL,
			hsk_level    INTEGER NOT NULL,
			hsk_label    TEXT NOT NULL,
			pos_raw      TEXT NOT NULL DEFAULT '',
			deck_order   INTEGER NOT NULL DEFAULT 0,
			anki_note_id INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_hsk_level ON hsk_syllabus_entries (hsk_level, deck_order);`,

		`CREATE TABLE IF NOT EXISTS radicals (
			radical       TEXT PRIMARY KEY,
			kangxi_number INTEGER NOT NULL UNIQUE,
			variants      TEXT NOT NULL DEFAULT '[]',
			stroke_count  INTEGER NOT NULL,
			pinyin        TEXT NOT NULL,
			name_pt       TEXT NOT NULL,
			meaning_pt    TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_radicals_strokes ON radicals (stroke_count, kangxi_number);`,

		`CREATE TABLE IF NOT EXISTS hanzi_confusables (
			id         TEXT PRIMARY KEY,
			user_id    TEXT NOT NULL DEFAULT '',
			hanzi_a    TEXT NOT NULL,
			hanzi_b    TEXT NOT NULL,
			kind       TEXT NOT NULL DEFAULT 'visual',
			note_pt    TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT '',
			UNIQUE (user_id, hanzi_a, hanzi_b)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_conf_a ON hanzi_confusables (hanzi_a, user_id);`,

		`CREATE TABLE IF NOT EXISTS corpus_sentences (
			tatoeba_id     INTEGER PRIMARY KEY,
			chinese_text   TEXT NOT NULL,
			pinyin_text    TEXT NOT NULL DEFAULT '',
			translation_pt TEXT NOT NULL DEFAULT '',
			translation_en TEXT NOT NULL DEFAULT '',
			hanzi_chars    TEXT NOT NULL DEFAULT '[]',
			char_len       INTEGER NOT NULL DEFAULT 0,
			hsk_max_level  INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_corpus_pt ON corpus_sentences (translation_pt, hsk_max_level, char_len);`,

		`CREATE TABLE IF NOT EXISTS corpus_sentence_hanzi (
			hanzi_char TEXT NOT NULL,
			tatoeba_id INTEGER NOT NULL,
			PRIMARY KEY (hanzi_char, tatoeba_id)
		) WITHOUT ROWID;`,

		`CREATE TABLE IF NOT EXISTS user_settings (
			user_id                    TEXT PRIMARY KEY,
			daily_new_hanzi_limit      INTEGER NOT NULL DEFAULT 10,
			daily_new_vocab_limit      INTEGER NOT NULL DEFAULT 15,
			daily_review_limit         INTEGER NOT NULL DEFAULT 200,
			enforce_hanzi_first_gate   INTEGER NOT NULL DEFAULT 1,
			hanzi_unlock_min_stability REAL NOT NULL DEFAULT 1.0,
			desired_retention          REAL NOT NULL DEFAULT 0.90,
			fsrs_weights               TEXT NOT NULL DEFAULT '[]',
			enabled_hanzi_facets       TEXT NOT NULL DEFAULT '["meaning"]',
			enabled_vocab_facets       TEXT NOT NULL DEFAULT '["meaning","audio"]',
			show_traditional           INTEGER NOT NULL DEFAULT 1,
			show_zhuyin                INTEGER NOT NULL DEFAULT 0,
			updated_at                 TEXT NOT NULL DEFAULT ''
		);`,

		`CREATE TABLE IF NOT EXISTS sentences (
			id               TEXT PRIMARY KEY,
			user_id          TEXT NOT NULL DEFAULT '',
			target_hanzi     TEXT NOT NULL DEFAULT '',
			target_vocab_id  TEXT NOT NULL DEFAULT '',
			chinese_text     TEXT NOT NULL,
			target_word_text TEXT NOT NULL DEFAULT '',
			target_pos       TEXT NOT NULL DEFAULT '',
			pinyin_text      TEXT NOT NULL DEFAULT '',
			translation_text TEXT NOT NULL DEFAULT '',
			source_type      TEXT NOT NULL DEFAULT 'web_extension',
			source_title     TEXT NOT NULL DEFAULT '',
			source_url       TEXT NOT NULL DEFAULT '',
			created_at       TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_sentences_user ON sentences (user_id, created_at DESC);`,

		`CREATE TABLE IF NOT EXISTS cards (
			id             TEXT PRIMARY KEY,
			user_id        TEXT NOT NULL,
			subject_type   TEXT NOT NULL,
			hanzi_literal  TEXT NOT NULL DEFAULT '',
			vocab_id       TEXT NOT NULL DEFAULT '',
			sentence_id    TEXT NOT NULL DEFAULT '',
			facet          TEXT NOT NULL DEFAULT 'meaning',
			state          TEXT NOT NULL DEFAULT 'new',
			due_at         TEXT NOT NULL,
			stability      REAL NOT NULL DEFAULT 0,
			difficulty     REAL NOT NULL DEFAULT 0,
			elapsed_days   INTEGER NOT NULL DEFAULT 0,
			scheduled_days INTEGER NOT NULL DEFAULT 0,
			reps           INTEGER NOT NULL DEFAULT 0,
			lapses         INTEGER NOT NULL DEFAULT 0,
			learning_step  INTEGER NOT NULL DEFAULT 0,
			last_review_at TEXT NOT NULL DEFAULT '',
			is_suspended   INTEGER NOT NULL DEFAULT 0,
			is_buried      INTEGER NOT NULL DEFAULT 0,
			created_at     TEXT NOT NULL,
			updated_at     TEXT NOT NULL,
			UNIQUE (user_id, subject_type, hanzi_literal, vocab_id, facet, sentence_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_cards_queue ON cards (user_id, subject_type, state, due_at);`,
		`CREATE INDEX IF NOT EXISTS idx_local_cards_hanzi ON cards (user_id, hanzi_literal);`,
		`CREATE INDEX IF NOT EXISTS idx_local_cards_vocab ON cards (user_id, vocab_id);`,

		`CREATE TABLE IF NOT EXISTS review_logs (
			id                 TEXT PRIMARY KEY,
			card_id            TEXT NOT NULL,
			user_id            TEXT NOT NULL,
			rating             INTEGER NOT NULL,
			state_before       TEXT NOT NULL,
			stability_before   REAL NOT NULL,
			difficulty_before  REAL NOT NULL,
			elapsed_days       INTEGER NOT NULL,
			scheduled_days     INTEGER NOT NULL,
			review_duration_ms INTEGER NOT NULL,
			reviewed_at        TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_revlogs_user ON review_logs (user_id, reviewed_at DESC);`,

		`CREATE TABLE IF NOT EXISTS sync_meta (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS sync_outbox (
			seq          INTEGER PRIMARY KEY AUTOINCREMENT,
			entity_type  TEXT NOT NULL,
			entity_id    TEXT NOT NULL,
			op           TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			created_at   TEXT NOT NULL,
			attempts     INTEGER NOT NULL DEFAULT 0,
			last_error   TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_outbox_entity ON sync_outbox (entity_type, entity_id);`,

		`CREATE TABLE IF NOT EXISTS reader_texts (
			id         TEXT PRIMARY KEY,
			user_id    TEXT NOT NULL,
			title      TEXT NOT NULL,
			content    TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_reader_texts_user ON reader_texts (user_id, updated_at DESC);`,

		`CREATE TABLE IF NOT EXISTS game_sentence_progress (
			user_id      TEXT NOT NULL,
			sentence_key TEXT NOT NULL,
			seen_count   INTEGER NOT NULL DEFAULT 0,
			pass_count   INTEGER NOT NULL DEFAULT 0,
			fail_count   INTEGER NOT NULL DEFAULT 0,
			mastery_tier INTEGER NOT NULL DEFAULT 0,
			last_seen_at TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (user_id, sentence_key)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_game_prog_user ON game_sentence_progress (user_id, last_seen_at DESC);`,

		`CREATE TABLE IF NOT EXISTS custom_game_sentences (
			id             TEXT PRIMARY KEY,
			user_id        TEXT NOT NULL,
			chinese_text   TEXT NOT NULL,
			pinyin_text    TEXT NOT NULL DEFAULT '',
			translation_pt TEXT NOT NULL DEFAULT '',
			source_note    TEXT NOT NULL DEFAULT '',
			created_at     TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_local_custom_game_user ON custom_game_sentences (user_id, created_at DESC);`,
		learningSchema,
		charAISchema,
		tutorSchema,
	}

	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("falha ao criar schema SQLite local: %w", err)
		}
	}
	if err := s.deduplicateFacetCards(ctx); err != nil {
		return err
	}
	if err := s.ensureCharAIColumns(ctx); err != nil {
		return err
	}
	if err := s.upgradeLearningItemsSchema(ctx); err != nil {
		return err
	}
	return s.importLegacyLearning(ctx)
}

// deduplicateFacetCards removes duplicate (user_id, subject_type, hanzi_literal, vocab_id, facet) cards
// (keeping the card with highest reps/stability) and enqueues card:delete events to clean Supabase Cloud.
func (s *Store) deduplicateFacetCards(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT user_id, subject_type, hanzi_literal, vocab_id, facet
		FROM cards
		GROUP BY user_id, subject_type, hanzi_literal, vocab_id, facet
		HAVING COUNT(*) > 1
	`)
	if err != nil {
		return fmt.Errorf("falha ao buscar cards duplicados: %w", err)
	}
	type dupGroup struct {
		userID, subj, hanzi, vocabID, facet string
	}
	var groups []dupGroup
	for rows.Next() {
		var g dupGroup
		if err := rows.Scan(&g.userID, &g.subj, &g.hanzi, &g.vocabID, &g.facet); err != nil {
			rows.Close()
			return err
		}
		groups = append(groups, g)
	}
	rows.Close()
	if len(groups) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, g := range groups {
		idRows, err := tx.QueryContext(ctx, `
			SELECT id FROM cards
			WHERE user_id = ? AND subject_type = ? AND hanzi_literal = ? AND vocab_id = ? AND facet = ?
			ORDER BY reps DESC, stability DESC, created_at ASC
		`, g.userID, g.subj, g.hanzi, g.vocabID, g.facet)
		if err != nil {
			return err
		}
		var ids []string
		for idRows.Next() {
			var id string
			if err := idRows.Scan(&id); err != nil {
				idRows.Close()
				return err
			}
			ids = append(ids, id)
		}
		idRows.Close()
		if len(ids) <= 1 {
			continue
		}
		for _, dupID := range ids[1:] {
			if _, err := tx.ExecContext(ctx, `DELETE FROM cards WHERE id = ? AND user_id = ?`, dupID, g.userID); err != nil {
				return err
			}
			if err := enqueueOutboxTx(ctx, tx, outboxEvent{
				EntityType: "card",
				EntityID:   dupID,
				Op:         "delete",
				Payload: map[string]string{
					"id":      dupID,
					"user_id": g.userID,
				},
			}); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// newUUID generates an RFC4122 v4 UUID using crypto/rand without external dependencies.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func formatTimeUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func formatTimePtrUTC(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTimeUTC(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err == nil {
		return t.UTC()
	}
	t, err = time.Parse(time.RFC3339, raw)
	if err == nil {
		return t.UTC()
	}
	return time.Time{}
}

func marshalJSONString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func unmarshalStringSlice(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func unmarshalInt16Slice(raw string) []int16 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []int16
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func unmarshalFloat64Slice(raw string) []float64 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []float64
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
