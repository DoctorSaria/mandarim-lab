package supabase

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
)

// TutorConfigRecord is the synced configuration record for the isolated Tutor AI profile.
type TutorConfigRecord struct {
	UserID                  string `json:"user_id,omitempty"`
	BaseURL                 string `json:"base_url"`
	APIKey                  string `json:"api_key"`
	Model                   string `json:"model"`
	ResponseMode            string `json:"response_mode"`
	PinyinMode              string `json:"pinyin_mode"`
	UseSRSContext           bool   `json:"use_srs_context"`
	AllowExampleSuggestions bool   `json:"allow_example_suggestions"`
	SourceDevice            string `json:"source_device"`
	UpdatedAt               string `json:"updated_at"`
}

// TutorThread represents a synced Tutor AI thread (context anchor or free study chat).
type TutorThread struct {
	ID             string  `json:"id"`
	UserID         string  `json:"user_id,omitempty"`
	Kind           string  `json:"kind"` // "context" | "chat"
	Title          string  `json:"title"`
	AnchorSentence string  `json:"anchor_sentence"`
	AnchorWord     string  `json:"anchor_word"`
	AnchorHanzi    string  `json:"anchor_hanzi"`
	SourceLabel    string  `json:"source_label"`
	ResponseMode   string  `json:"response_mode"`
	PinyinMode     string  `json:"pinyin_mode"`
	UseSRSContext  bool    `json:"use_srs_context"`
	ModelOverride  string  `json:"model_override"`
	SourceDevice   string  `json:"source_device"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
	DeletedAt      *string `json:"deleted_at,omitempty"`
}

// TutorMessage represents a synced Tutor AI message.
type TutorMessage struct {
	ID           string          `json:"id"`
	ThreadID     string          `json:"thread_id"`
	UserID       string          `json:"user_id,omitempty"`
	Role         string          `json:"role"` // "user" | "assistant"
	Lens         string          `json:"lens"`
	Content      string          `json:"content"`
	Model        string          `json:"model"`
	MetaJSON     json.RawMessage `json:"meta_json"`
	IsPinned     bool            `json:"is_pinned"`
	SourceDevice string          `json:"source_device"`
	CreatedAt    string          `json:"created_at"`
	UpdatedAt    string          `json:"updated_at"`
	DeletedAt    *string         `json:"deleted_at,omitempty"`
}

// UserWordExample represents a user-approved example sentence saved for a target word.
type UserWordExample struct {
	ID            string  `json:"id"`
	UserID        string  `json:"user_id,omitempty"`
	TargetWord    string  `json:"target_word"`
	ChineseText   string  `json:"chinese_text"`
	PinyinText    string  `json:"pinyin_text"`
	TranslationPT string  `json:"translation_pt"`
	Source        string  `json:"source"` // "tutor_ai" | "manual"
	ThreadID      *string `json:"thread_id,omitempty"`
	SourceDevice  string  `json:"source_device"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
	DeletedAt     *string `json:"deleted_at,omitempty"`
}

// TutorSyncPayload is the shared wire payload for apply_tutor_sync and get_mobile_tutor_state.
type TutorSyncPayload struct {
	Config       *TutorConfigRecord `json:"config,omitempty"`
	Threads      []TutorThread      `json:"threads,omitempty"`
	Messages     []TutorMessage     `json:"messages,omitempty"`
	WordExamples []UserWordExample  `json:"word_examples,omitempty"`
}

// ApplyTutorSync applies a PC-first Tutor sync payload in Supabase PostgreSQL.
func ApplyTutorSync(ctx context.Context, pool *pgxpool.Pool, userID string, payload TutorSyncPayload) error {
	if userID == "" {
		return nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("falha ao serializar payload de sync do Tutor: %w", err)
	}
	if _, err := pool.Exec(ctx, `SELECT public.apply_tutor_sync($1::uuid, $2::jsonb)`, userID, raw); err != nil {
		return fmt.Errorf("falha ao aplicar sync do Tutor no Supabase: %w", err)
	}
	return nil
}

// GetTutorState reads the full synced Tutor state for userID from Supabase PostgreSQL.
func GetTutorState(ctx context.Context, pool *pgxpool.Pool, userID string) (TutorSyncPayload, error) {
	var out TutorSyncPayload
	if userID == "" {
		return out, nil
	}
	var cfgPtr *TutorConfigRecord
	row := pool.QueryRow(ctx, `
		SELECT base_url, api_key, model, response_mode, pinyin_mode,
		       use_srs_context, allow_example_suggestions, source_device, updated_at
		FROM public.tutor_config WHERE user_id = $1::uuid
	`, userID)
	var cfg TutorConfigRecord
	var cfgUpdated time.Time
	if err := row.Scan(
		&cfg.BaseURL, &cfg.APIKey, &cfg.Model, &cfg.ResponseMode, &cfg.PinyinMode,
		&cfg.UseSRSContext, &cfg.AllowExampleSuggestions, &cfg.SourceDevice, &cfgUpdated,
	); err == nil {
		cfg.UserID = userID
		cfg.UpdatedAt = cfgUpdated.UTC().Format(time.RFC3339Nano)
		cfgPtr = &cfg
	}
	out.Config = cfgPtr

	tRows, err := pool.Query(ctx, `
		SELECT id::text, kind, title, anchor_sentence, anchor_word, anchor_hanzi,
		       source_label, response_mode, pinyin_mode, use_srs_context, model_override,
		       source_device, created_at, updated_at, deleted_at
		FROM public.tutor_threads WHERE user_id = $1::uuid ORDER BY updated_at DESC
	`, userID)
	if err != nil {
		return out, fmt.Errorf("falha ao listar threads do Tutor no Supabase: %w", err)
	}
	defer tRows.Close()
	for tRows.Next() {
		var th TutorThread
		var ca, ua time.Time
		var da *time.Time
		if err := tRows.Scan(
			&th.ID, &th.Kind, &th.Title, &th.AnchorSentence, &th.AnchorWord, &th.AnchorHanzi,
			&th.SourceLabel, &th.ResponseMode, &th.PinyinMode, &th.UseSRSContext, &th.ModelOverride,
			&th.SourceDevice, &ca, &ua, &da,
		); err != nil {
			return out, err
		}
		th.UserID = userID
		th.CreatedAt = ca.UTC().Format(time.RFC3339Nano)
		th.UpdatedAt = ua.UTC().Format(time.RFC3339Nano)
		if da != nil {
			s := da.UTC().Format(time.RFC3339Nano)
			th.DeletedAt = &s
		}
		out.Threads = append(out.Threads, th)
	}
	if err := tRows.Err(); err != nil {
		return out, err
	}

	mRows, err := pool.Query(ctx, `
		SELECT id::text, thread_id::text, role, lens, content, model, meta_json,
		       is_pinned, source_device, created_at, updated_at, deleted_at
		FROM public.tutor_messages WHERE user_id = $1::uuid ORDER BY created_at ASC
	`, userID)
	if err != nil {
		return out, fmt.Errorf("falha ao listar mensagens do Tutor no Supabase: %w", err)
	}
	defer mRows.Close()
	for mRows.Next() {
		var m TutorMessage
		var ca, ua time.Time
		var da *time.Time
		if err := mRows.Scan(
			&m.ID, &m.ThreadID, &m.Role, &m.Lens, &m.Content, &m.Model, &m.MetaJSON,
			&m.IsPinned, &m.SourceDevice, &ca, &ua, &da,
		); err != nil {
			return out, err
		}
		m.UserID = userID
		m.CreatedAt = ca.UTC().Format(time.RFC3339Nano)
		m.UpdatedAt = ua.UTC().Format(time.RFC3339Nano)
		if da != nil {
			s := da.UTC().Format(time.RFC3339Nano)
			m.DeletedAt = &s
		}
		if len(m.MetaJSON) == 0 {
			m.MetaJSON = json.RawMessage("{}")
		}
		out.Messages = append(out.Messages, m)
	}
	if err := mRows.Err(); err != nil {
		return out, err
	}

	eRows, err := pool.Query(ctx, `
		SELECT id::text, target_word, chinese_text, pinyin_text, translation_pt,
		       source, thread_id::text, source_device, created_at, updated_at, deleted_at
		FROM public.user_word_examples WHERE user_id = $1::uuid ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return out, fmt.Errorf("falha ao listar exemplos salvos no Supabase: %w", err)
	}
	defer eRows.Close()
	for eRows.Next() {
		var ex UserWordExample
		var tid *string
		var ca, ua time.Time
		var da *time.Time
		if err := eRows.Scan(
			&ex.ID, &ex.TargetWord, &ex.ChineseText, &ex.PinyinText, &ex.TranslationPT,
			&ex.Source, &tid, &ex.SourceDevice, &ca, &ua, &da,
		); err != nil {
			return out, err
		}
		ex.UserID = userID
		ex.ThreadID = tid
		ex.CreatedAt = ca.UTC().Format(time.RFC3339Nano)
		ex.UpdatedAt = ua.UTC().Format(time.RFC3339Nano)
		if da != nil {
			s := da.UTC().Format(time.RFC3339Nano)
			ex.DeletedAt = &s
		}
		out.WordExamples = append(out.WordExamples, ex)
	}
	return out, eRows.Err()
}

// ListUserWordExamplesPG returns active saved examples for targetWord from Postgres.
func ListUserWordExamplesPG(ctx context.Context, pool *pgxpool.Pool, userID, targetWord string) ([]UserWordExample, error) {
	w := strings.TrimSpace(targetWord)
	if userID == "" {
		return nil, nil
	}
	rows, err := pool.Query(ctx, `
		SELECT id::text, target_word, chinese_text, pinyin_text, translation_pt,
		       source, thread_id::text, source_device, created_at, updated_at
		FROM public.user_word_examples
		WHERE user_id = $1::uuid AND deleted_at IS NULL AND ($2 = '' OR target_word = $2)
		ORDER BY created_at DESC
		LIMIT 50
	`, userID, w)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserWordExample
	for rows.Next() {
		var ex UserWordExample
		var tid *string
		var ca, ua time.Time
		if err := rows.Scan(&ex.ID, &ex.TargetWord, &ex.ChineseText, &ex.PinyinText, &ex.TranslationPT, &ex.Source, &tid, &ex.SourceDevice, &ca, &ua); err != nil {
			return nil, err
		}
		ex.UserID = userID
		ex.ThreadID = tid
		ex.CreatedAt = ca.UTC().Format(time.RFC3339Nano)
		ex.UpdatedAt = ua.UTC().Format(time.RFC3339Nano)
		out = append(out, ex)
	}
	return out, rows.Err()
}

// NormalizeTutorConfigRecord fills safe defaults for TutorConfigRecord.
func NormalizeTutorConfigRecord(userID string, cfg TutorConfigRecord) TutorConfigRecord {
	cfg.UserID = userID
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = llm.DefaultGeminiBaseURL
	}
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Model == "" {
		cfg.Model = llm.DefaultTutorModel
	}
	cfg.ResponseMode = llm.NormalizeTutorResponseMode(cfg.ResponseMode)
	cfg.PinyinMode = llm.NormalizeTutorPinyinMode(cfg.PinyinMode)
	if cfg.SourceDevice != "mobile" && cfg.SourceDevice != "extension" {
		cfg.SourceDevice = "desktop"
	}
	if strings.TrimSpace(cfg.UpdatedAt) == "" {
		cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return cfg
}

// ValidateUserWordExample validates and prepares a UserWordExample for persistence.
func ValidateUserWordExample(userID string, ex UserWordExample) (UserWordExample, error) {
	ex.UserID = userID
	ex.TargetWord = strings.TrimSpace(ex.TargetWord)
	ex.ChineseText = strings.TrimSpace(ex.ChineseText)
	ex.PinyinText = strings.TrimSpace(ex.PinyinText)
	ex.TranslationPT = strings.TrimSpace(ex.TranslationPT)
	if ex.TargetWord == "" || ex.ChineseText == "" {
		return ex, fmt.Errorf("%w: palavra alvo e frase em chinês são obrigatórias", domain.ErrInvalidInput)
	}
	if ex.ID == "" {
		ex.ID = uuid.NewString()
	}
	if ex.Source != "manual" {
		ex.Source = "tutor_ai"
	}
	if ex.SourceDevice != "mobile" && ex.SourceDevice != "extension" {
		ex.SourceDevice = "desktop"
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if ex.CreatedAt == "" {
		ex.CreatedAt = now
	}
	ex.UpdatedAt = now
	return ex, nil
}
