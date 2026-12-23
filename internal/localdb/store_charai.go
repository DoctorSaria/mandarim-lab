package localdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
)

const charAISchema = `
CREATE TABLE IF NOT EXISTS charai_personas (
	id              TEXT PRIMARY KEY,
	user_id         TEXT NOT NULL DEFAULT '',
	user_name       TEXT NOT NULL DEFAULT '',
	name            TEXT NOT NULL,
	description     TEXT NOT NULL DEFAULT '',
	scenario        TEXT NOT NULL DEFAULT '',
	characteristics TEXT NOT NULL DEFAULT '',
	speech_style    TEXT NOT NULL DEFAULT '',
	limitations     TEXT NOT NULL DEFAULT '',
	first_message   TEXT NOT NULL DEFAULT '',
	system_persona  TEXT NOT NULL DEFAULT '',
	temperature     REAL NOT NULL DEFAULT 0.85,
	created_at      TEXT NOT NULL,
	updated_at      TEXT NOT NULL,
	deleted_at      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_local_charai_personas_user ON charai_personas (user_id, deleted_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS charai_threads (
	id                   TEXT PRIMARY KEY,
	user_id              TEXT NOT NULL DEFAULT '',
	persona_id           TEXT NOT NULL DEFAULT '',
	title                TEXT NOT NULL DEFAULT '',
	prompt_mode          TEXT NOT NULL DEFAULT 'pt_pref',
	mandarin_level       INTEGER NOT NULL DEFAULT 2,
	memory_limit         INTEGER NOT NULL DEFAULT 18,
	model_override       TEXT NOT NULL DEFAULT '',
	scene_context        TEXT NOT NULL DEFAULT '',
	memory_summary       TEXT NOT NULL DEFAULT '',
	auto_summarize       INTEGER NOT NULL DEFAULT 0,
	summarized_msg_count INTEGER NOT NULL DEFAULT 0,
	created_at           TEXT NOT NULL,
	updated_at           TEXT NOT NULL,
	deleted_at           TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_local_charai_threads_user ON charai_threads (user_id, deleted_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS charai_messages (
	id         TEXT PRIMARY KEY,
	thread_id  TEXT NOT NULL,
	user_id    TEXT NOT NULL DEFAULT '',
	role       TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
	content    TEXT NOT NULL,
	model      TEXT NOT NULL DEFAULT '',
	meta_json  TEXT NOT NULL DEFAULT '{}',
	is_pinned  INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	deleted_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_local_charai_messages_thread ON charai_messages (thread_id, deleted_at, created_at ASC);
`

func (s *Store) ensureCharAIColumns(ctx context.Context) error {
	migrations := []struct {
		table string
		col   string
		ddl   string
	}{
		{"charai_personas", "user_name", `ALTER TABLE charai_personas ADD COLUMN user_name TEXT NOT NULL DEFAULT ''`},
		{"charai_personas", "scenario", `ALTER TABLE charai_personas ADD COLUMN scenario TEXT NOT NULL DEFAULT ''`},
		{"charai_personas", "characteristics", `ALTER TABLE charai_personas ADD COLUMN characteristics TEXT NOT NULL DEFAULT ''`},
		{"charai_personas", "speech_style", `ALTER TABLE charai_personas ADD COLUMN speech_style TEXT NOT NULL DEFAULT ''`},
		{"charai_personas", "limitations", `ALTER TABLE charai_personas ADD COLUMN limitations TEXT NOT NULL DEFAULT ''`},
		{"charai_personas", "first_message", `ALTER TABLE charai_personas ADD COLUMN first_message TEXT NOT NULL DEFAULT ''`},
		{"charai_threads", "scene_context", `ALTER TABLE charai_threads ADD COLUMN scene_context TEXT NOT NULL DEFAULT ''`},
		{"charai_threads", "mandarin_level", `ALTER TABLE charai_threads ADD COLUMN mandarin_level INTEGER NOT NULL DEFAULT 2`},
		{"charai_threads", "memory_limit", `ALTER TABLE charai_threads ADD COLUMN memory_limit INTEGER NOT NULL DEFAULT 18`},
		{"charai_threads", "model_override", `ALTER TABLE charai_threads ADD COLUMN model_override TEXT NOT NULL DEFAULT ''`},
		{"charai_threads", "memory_summary", `ALTER TABLE charai_threads ADD COLUMN memory_summary TEXT NOT NULL DEFAULT ''`},
		{"charai_threads", "auto_summarize", `ALTER TABLE charai_threads ADD COLUMN auto_summarize INTEGER NOT NULL DEFAULT 0`},
		{"charai_threads", "summarized_msg_count", `ALTER TABLE charai_threads ADD COLUMN summarized_msg_count INTEGER NOT NULL DEFAULT 0`},
		{"charai_messages", "is_pinned", `ALTER TABLE charai_messages ADD COLUMN is_pinned INTEGER NOT NULL DEFAULT 0`},
	}

	existing := make(map[string]map[string]bool)
	for _, tbl := range []string{"charai_personas", "charai_threads", "charai_messages"} {
		cols := make(map[string]bool)
		rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, tbl))
		if err != nil {
			return fmt.Errorf("falha ao inspecionar tabela %s: %w", tbl, err)
		}
		for rows.Next() {
			var cid int
			var name, ctype string
			var notnull int
			var dflt sql.NullString
			var pk int
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				rows.Close()
				return fmt.Errorf("falha ao ler colunas de %s: %w", tbl, err)
			}
			cols[name] = true
		}
		rows.Close()
		existing[tbl] = cols
	}

	for _, m := range migrations {
		if existing[m.table][m.col] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, m.ddl); err != nil {
			return fmt.Errorf("falha ao migrar coluna %s.%s: %w", m.table, m.col, err)
		}
	}
	return nil
}

// CharAIPersona is a local-only editable character/scenario card for Char AI.
// Modeled with UUID, UTC timestamps, and soft-delete tombstone for optional future sync.
type CharAIPersona struct {
	ID              string  `json:"id"`
	UserID          string  `json:"user_id"`
	UserName        string  `json:"user_name"`
	Name            string  `json:"name"`
	Description     string  `json:"description"`
	Scenario        string  `json:"scenario"`
	Characteristics string  `json:"characteristics"`
	SpeechStyle     string  `json:"speech_style"`
	Limitations     string  `json:"limitations"`
	FirstMessage    string  `json:"first_message"`
	SystemPersona   string  `json:"system_persona,omitempty"`
	Temperature     float64 `json:"temperature"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
	DeletedAt       string  `json:"deleted_at,omitempty"`
}

// CharAIThread is a local-only conversation thread with its own mandarin_level, memory_limit, model_override, scene_context, and AI memory_summary.
type CharAIThread struct {
	ID                 string `json:"id"`
	UserID             string `json:"user_id"`
	PersonaID          string `json:"persona_id"`
	Title              string `json:"title"`
	PromptMode         string `json:"prompt_mode"`
	MandarinLevel      int    `json:"mandarin_level"`
	MemoryLimit        int    `json:"memory_limit"`
	ModelOverride      string `json:"model_override"`
	SceneContext       string `json:"scene_context"`
	MemorySummary      string `json:"memory_summary"`
	AutoSummarize      bool   `json:"auto_summarize"`
	SummarizedMsgCount int    `json:"summarized_msg_count"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	DeletedAt          string `json:"deleted_at,omitempty"`
}

// CharAIThreadUpdate describes optional partial updates to a conversation thread.
type CharAIThreadUpdate struct {
	PersonaID          *string
	Title              *string
	PromptMode         *string
	MandarinLevel      *int
	MemoryLimit        *int
	ModelOverride      *string
	SceneContext       *string
	MemorySummary      *string
	AutoSummarize      *bool
	SummarizedMsgCount *int
}

// CharAIMessage is a single local-only user or assistant message inside a thread.
type CharAIMessage struct {
	ID        string `json:"id"`
	ThreadID  string `json:"thread_id"`
	UserID    string `json:"user_id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Model     string `json:"model"`
	MetaJSON  string `json:"meta_json"`
	IsPinned  bool   `json:"is_pinned"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	DeletedAt string `json:"deleted_at,omitempty"`
}

func clampCharAITemp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 2 {
		return 2
	}
	return v
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max])) + "…"
}

func starterCharAIPersona(userID, defaultUserName, now string) CharAIPersona {
	return CharAIPersona{
		ID:              newUUID(),
		UserID:          userID,
		UserName:        strings.TrimSpace(defaultUserName),
		Name:            "Mei",
		Description:     "Amiga de cafeteria em Xangai para conversar no dia a dia.",
		Scenario:        "Fim de tarde em uma cafeteria tranquila em Xangai, com chuva fina na janela e duas xícaras quentes na mesa.",
		Characteristics: "Tenho 24 anos, sou barista, curiosa, acolhedora e bem-humorada. Gosto de música, jogos, viagens e conversas leves sobre o dia a dia.",
		SpeechStyle:     "Falo de forma natural e próxima, soltando expressões e frases curtas em Mandarim direto na fala sem traduzir.",
		Limitations:     "Não ajo como professora rígida, não corrijo nem traduzo minhas próprias frases em chinês e nunca saio do personagem.",
		FirstMessage:    "(eu apoio os cotovelos no balcão enquanto preparo dois cafés) Oi! Que bom que você apareceu. 你今天怎么样？ Como foi seu dia hoje?",
		Temperature:     0.85,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// EnsureDefaultCharAIPersona resets any legacy unstructured starter persona and seeds one structured starter persona if needed.
func (s *Store) EnsureDefaultCharAIPersona(ctx context.Context, userID, defaultUserName string) error {
	now := formatTimeUTC(time.Now().UTC())
	starter := starterCharAIPersona(userID, defaultUserName, now)

	_, err := s.db.ExecContext(ctx, `
		UPDATE charai_personas
		SET user_name = CASE WHEN user_name = '' THEN ? ELSE user_name END,
		    name = ?,
		    description = ?,
		    scenario = ?,
		    characteristics = ?,
		    speech_style = ?,
		    limitations = ?,
		    first_message = ?,
		    system_persona = '',
		    updated_at = ?
		WHERE user_id = ? AND name = 'Mei · Cafeteria em Xangai' AND scenario = '' AND deleted_at = ''
	`, starter.UserName, starter.Name, starter.Description, starter.Scenario, starter.Characteristics, starter.SpeechStyle, starter.Limitations, starter.FirstMessage, now, userID)
	if err != nil {
		return fmt.Errorf("falha ao atualizar persona inicial Char AI: %w", err)
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM charai_personas WHERE user_id = ?`, userID).Scan(&total); err != nil {
		return fmt.Errorf("falha ao verificar personas Char AI: %w", err)
	}
	if total > 0 {
		return nil
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO charai_personas (
			id, user_id, user_name, name, description, scenario, characteristics, speech_style, limitations, first_message, system_persona, temperature, created_at, updated_at, deleted_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, '')
	`,
		starter.ID,
		starter.UserID,
		starter.UserName,
		starter.Name,
		starter.Description,
		starter.Scenario,
		starter.Characteristics,
		starter.SpeechStyle,
		starter.Limitations,
		starter.FirstMessage,
		starter.Temperature,
		starter.CreatedAt,
		starter.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("falha ao criar persona inicial Char AI: %w", err)
	}
	return nil
}

// ListCharAIPersonas returns active (non-deleted) personas for userID.
func (s *Store) ListCharAIPersonas(ctx context.Context, userID, defaultUserName string) ([]CharAIPersona, error) {
	if err := s.EnsureDefaultCharAIPersona(ctx, userID, defaultUserName); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, user_name, name, description, scenario, characteristics, speech_style, limitations, first_message, system_persona, temperature, created_at, updated_at, deleted_at
		FROM charai_personas
		WHERE user_id = ? AND deleted_at = ''
		ORDER BY updated_at DESC, name ASC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar personas Char AI: %w", err)
	}
	defer rows.Close()

	out := make([]CharAIPersona, 0)
	for rows.Next() {
		var p CharAIPersona
		if err := rows.Scan(
			&p.ID, &p.UserID, &p.UserName, &p.Name, &p.Description,
			&p.Scenario, &p.Characteristics, &p.SpeechStyle, &p.Limitations, &p.FirstMessage,
			&p.SystemPersona, &p.Temperature, &p.CreatedAt, &p.UpdatedAt, &p.DeletedAt,
		); err != nil {
			return nil, fmt.Errorf("falha ao ler persona Char AI: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro ao iterar personas Char AI: %w", err)
	}
	return out, nil
}

// GetCharAIPersona fetches one active persona by ID.
func (s *Store) GetCharAIPersona(ctx context.Context, userID, id string) (CharAIPersona, error) {
	var p CharAIPersona
	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, user_name, name, description, scenario, characteristics, speech_style, limitations, first_message, system_persona, temperature, created_at, updated_at, deleted_at
		FROM charai_personas
		WHERE user_id = ? AND id = ? AND deleted_at = ''
	`, userID, strings.TrimSpace(id)).Scan(
		&p.ID, &p.UserID, &p.UserName, &p.Name, &p.Description,
		&p.Scenario, &p.Characteristics, &p.SpeechStyle, &p.Limitations, &p.FirstMessage,
		&p.SystemPersona, &p.Temperature, &p.CreatedAt, &p.UpdatedAt, &p.DeletedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return CharAIPersona{}, domain.ErrNotFound
	}
	if err != nil {
		return CharAIPersona{}, fmt.Errorf("falha ao buscar persona Char AI: %w", err)
	}
	return p, nil
}

// SaveCharAIPersona creates or updates a persona locally (no sync_outbox writes).
func (s *Store) SaveCharAIPersona(ctx context.Context, userID string, p CharAIPersona) (CharAIPersona, error) {
	p.UserName = strings.TrimSpace(p.UserName)
	p.Name = strings.TrimSpace(p.Name)
	p.Description = strings.TrimSpace(p.Description)
	p.Scenario = strings.TrimSpace(p.Scenario)
	p.Characteristics = strings.TrimSpace(p.Characteristics)
	p.SpeechStyle = strings.TrimSpace(p.SpeechStyle)
	p.Limitations = strings.TrimSpace(p.Limitations)
	p.FirstMessage = strings.TrimSpace(p.FirstMessage)
	p.SystemPersona = strings.TrimSpace(p.SystemPersona)
	if p.Name == "" {
		return CharAIPersona{}, fmt.Errorf("nome da persona obrigatório")
	}
	if p.Temperature == 0 && p.ID == "" {
		p.Temperature = 0.85
	}
	p.Temperature = clampCharAITemp(p.Temperature)
	now := formatTimeUTC(time.Now().UTC())
	p.UserID = userID
	p.ID = strings.TrimSpace(p.ID)

	if p.ID == "" {
		p.ID = newUUID()
		p.CreatedAt = now
		p.UpdatedAt = now
		p.DeletedAt = ""
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO charai_personas (
				id, user_id, user_name, name, description, scenario, characteristics, speech_style, limitations, first_message, system_persona, temperature, created_at, updated_at, deleted_at
			)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '')
		`, p.ID, userID, p.UserName, p.Name, p.Description, p.Scenario, p.Characteristics, p.SpeechStyle, p.Limitations, p.FirstMessage, p.SystemPersona, p.Temperature, p.CreatedAt, p.UpdatedAt); err != nil {
			return CharAIPersona{}, fmt.Errorf("falha ao criar persona Char AI: %w", err)
		}
		return p, nil
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE charai_personas
		SET user_name = ?, name = ?, description = ?, scenario = ?, characteristics = ?, speech_style = ?, limitations = ?, first_message = ?, system_persona = ?, temperature = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, p.UserName, p.Name, p.Description, p.Scenario, p.Characteristics, p.SpeechStyle, p.Limitations, p.FirstMessage, p.SystemPersona, p.Temperature, now, p.ID, userID)
	if err != nil {
		return CharAIPersona{}, fmt.Errorf("falha ao atualizar persona Char AI: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return CharAIPersona{}, domain.ErrNotFound
	}
	return s.GetCharAIPersona(ctx, userID, p.ID)
}

// DeleteCharAIPersona soft-deletes a persona locally by setting deleted_at.
func (s *Store) DeleteCharAIPersona(ctx context.Context, userID, id string) error {
	now := formatTimeUTC(time.Now().UTC())
	res, err := s.db.ExecContext(ctx, `
		UPDATE charai_personas
		SET deleted_at = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, now, now, strings.TrimSpace(id), userID)
	if err != nil {
		return fmt.Errorf("falha ao remover persona Char AI: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ListCharAIThreads returns active conversation threads ordered by most recently updated.
func (s *Store) ListCharAIThreads(ctx context.Context, userID string, limit int) ([]CharAIThread, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, persona_id, title, prompt_mode, mandarin_level, memory_limit, model_override, scene_context, memory_summary, auto_summarize, summarized_msg_count, created_at, updated_at, deleted_at
		FROM charai_threads
		WHERE user_id = ? AND deleted_at = ''
		ORDER BY updated_at DESC
		LIMIT ?
	`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar conversas Char AI: %w", err)
	}
	defer rows.Close()

	out := make([]CharAIThread, 0)
	for rows.Next() {
		var th CharAIThread
		var autoSum int
		if err := rows.Scan(
			&th.ID, &th.UserID, &th.PersonaID, &th.Title, &th.PromptMode,
			&th.MandarinLevel, &th.MemoryLimit, &th.ModelOverride, &th.SceneContext,
			&th.MemorySummary, &autoSum, &th.SummarizedMsgCount,
			&th.CreatedAt, &th.UpdatedAt, &th.DeletedAt,
		); err != nil {
			return nil, fmt.Errorf("falha ao ler conversa Char AI: %w", err)
		}
		th.AutoSummarize = autoSum != 0
		th.MandarinLevel = llm.ClampMandarinLevel(th.MandarinLevel)
		th.MemoryLimit = llm.ClampMemoryLimit(th.MemoryLimit)
		out = append(out, th)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro ao iterar conversas Char AI: %w", err)
	}
	return out, nil
}

// GetCharAIThread fetches one active thread by ID.
func (s *Store) GetCharAIThread(ctx context.Context, userID, id string) (CharAIThread, error) {
	var th CharAIThread
	var autoSum int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, persona_id, title, prompt_mode, mandarin_level, memory_limit, model_override, scene_context, memory_summary, auto_summarize, summarized_msg_count, created_at, updated_at, deleted_at
		FROM charai_threads
		WHERE user_id = ? AND id = ? AND deleted_at = ''
	`, userID, strings.TrimSpace(id)).Scan(
		&th.ID, &th.UserID, &th.PersonaID, &th.Title, &th.PromptMode,
		&th.MandarinLevel, &th.MemoryLimit, &th.ModelOverride, &th.SceneContext,
		&th.MemorySummary, &autoSum, &th.SummarizedMsgCount,
		&th.CreatedAt, &th.UpdatedAt, &th.DeletedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return CharAIThread{}, domain.ErrNotFound
	}
	if err != nil {
		return CharAIThread{}, fmt.Errorf("falha ao buscar conversa Char AI: %w", err)
	}
	th.AutoSummarize = autoSum != 0
	th.MandarinLevel = llm.ClampMandarinLevel(th.MandarinLevel)
	th.MemoryLimit = llm.ClampMemoryLimit(th.MemoryLimit)
	return th, nil
}

// CreateCharAIThread creates a new local conversation thread with UUID, mandarin_level, memory_limit, optional model_override, scene_context, and optional persona first_message.
func (s *Store) CreateCharAIThread(ctx context.Context, userID string, init CharAIThread) (CharAIThread, error) {
	now := formatTimeUTC(time.Now().UTC())
	level := llm.ClampMandarinLevel(init.MandarinLevel)
	mode := string(llm.ModeForMandarinLevel(level))
	if strings.TrimSpace(init.PromptMode) == string(llm.PromptModeZHPref) && init.MandarinLevel == 0 {
		level = 4
		mode = string(llm.PromptModeZHPref)
	}
	memLimit := llm.ClampMemoryLimit(init.MemoryLimit)
	cleanTitle := truncateRunes(init.Title, 80)
	if cleanTitle == "" {
		cleanTitle = "Nova conversa"
	}
	th := CharAIThread{
		ID:                 newUUID(),
		UserID:             userID,
		PersonaID:          strings.TrimSpace(init.PersonaID),
		Title:              cleanTitle,
		PromptMode:         mode,
		MandarinLevel:      level,
		MemoryLimit:        memLimit,
		ModelOverride:      strings.TrimSpace(init.ModelOverride),
		SceneContext:       strings.TrimSpace(init.SceneContext),
		MemorySummary:      strings.TrimSpace(init.MemorySummary),
		AutoSummarize:      init.AutoSummarize,
		SummarizedMsgCount: init.SummarizedMsgCount,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	var firstMsg string
	if th.PersonaID != "" {
		if p, err := s.GetCharAIPersona(ctx, userID, th.PersonaID); err == nil {
			firstMsg = strings.TrimSpace(p.FirstMessage)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CharAIThread{}, fmt.Errorf("falha ao iniciar transação Char AI: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO charai_threads (
			id, user_id, persona_id, title, prompt_mode, mandarin_level, memory_limit, model_override, scene_context, memory_summary, auto_summarize, summarized_msg_count, created_at, updated_at, deleted_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '')
	`, th.ID, th.UserID, th.PersonaID, th.Title, th.PromptMode, th.MandarinLevel, th.MemoryLimit, th.ModelOverride, th.SceneContext, th.MemorySummary, boolToInt(th.AutoSummarize), th.SummarizedMsgCount, th.CreatedAt, th.UpdatedAt); err != nil {
		return CharAIThread{}, fmt.Errorf("falha ao criar conversa Char AI: %w", err)
	}

	if firstMsg != "" {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO charai_messages (id, thread_id, user_id, role, content, model, meta_json, is_pinned, created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, 'assistant', ?, '', '{"source":"first_message"}', 0, ?, ?, '')
		`, newUUID(), th.ID, userID, firstMsg, now, now); err != nil {
			return CharAIThread{}, fmt.Errorf("falha ao gravar primeira fala da persona: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return CharAIThread{}, fmt.Errorf("falha ao confirmar criação de conversa Char AI: %w", err)
	}
	return th, nil
}

// UpdateCharAIThread applies partial updates to an existing thread.
func (s *Store) UpdateCharAIThread(ctx context.Context, userID, id string, upd CharAIThreadUpdate) (CharAIThread, error) {
	cur, err := s.GetCharAIThread(ctx, userID, id)
	if err != nil {
		return CharAIThread{}, err
	}
	if upd.PersonaID != nil && strings.TrimSpace(*upd.PersonaID) != "" {
		cur.PersonaID = strings.TrimSpace(*upd.PersonaID)
	}
	if upd.Title != nil && strings.TrimSpace(*upd.Title) != "" {
		cur.Title = truncateRunes(*upd.Title, 80)
	}
	if upd.MandarinLevel != nil {
		cur.MandarinLevel = llm.ClampMandarinLevel(*upd.MandarinLevel)
		cur.PromptMode = string(llm.ModeForMandarinLevel(cur.MandarinLevel))
	} else if upd.PromptMode != nil && strings.TrimSpace(*upd.PromptMode) != "" {
		mode := llm.NormalizePromptMode(*upd.PromptMode)
		cur.PromptMode = string(mode)
		if mode == llm.PromptModeZHPref {
			cur.MandarinLevel = 4
		} else if cur.MandarinLevel == 4 {
			cur.MandarinLevel = llm.DefaultMandarinLevel
		}
	}
	if upd.MemoryLimit != nil {
		cur.MemoryLimit = llm.ClampMemoryLimit(*upd.MemoryLimit)
	}
	if upd.ModelOverride != nil {
		cur.ModelOverride = strings.TrimSpace(*upd.ModelOverride)
	}
	if upd.SceneContext != nil {
		cur.SceneContext = strings.TrimSpace(*upd.SceneContext)
	}
	if upd.MemorySummary != nil {
		cur.MemorySummary = strings.TrimSpace(*upd.MemorySummary)
	}
	if upd.AutoSummarize != nil {
		cur.AutoSummarize = *upd.AutoSummarize
	}
	if upd.SummarizedMsgCount != nil {
		if *upd.SummarizedMsgCount < 0 {
			cur.SummarizedMsgCount = 0
		} else {
			cur.SummarizedMsgCount = *upd.SummarizedMsgCount
		}
	}
	now := formatTimeUTC(time.Now().UTC())
	if _, err := s.db.ExecContext(ctx, `
		UPDATE charai_threads
		SET persona_id = ?, title = ?, prompt_mode = ?, mandarin_level = ?, memory_limit = ?, model_override = ?, scene_context = ?, memory_summary = ?, auto_summarize = ?, summarized_msg_count = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, cur.PersonaID, cur.Title, cur.PromptMode, cur.MandarinLevel, cur.MemoryLimit, cur.ModelOverride, cur.SceneContext, cur.MemorySummary, boolToInt(cur.AutoSummarize), cur.SummarizedMsgCount, now, cur.ID, userID); err != nil {
		return CharAIThread{}, fmt.Errorf("falha ao atualizar conversa Char AI: %w", err)
	}
	cur.UpdatedAt = now
	return cur, nil
}

// DeleteCharAIThread soft-deletes a thread and all of its messages in a single transaction.
func (s *Store) DeleteCharAIThread(ctx context.Context, userID, id string) error {
	cleanID := strings.TrimSpace(id)
	now := formatTimeUTC(time.Now().UTC())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("falha ao iniciar transação Char AI: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE charai_threads
		SET deleted_at = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, now, now, cleanID, userID)
	if err != nil {
		return fmt.Errorf("falha ao remover conversa Char AI: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE charai_messages
		SET deleted_at = ?, updated_at = ?
		WHERE thread_id = ? AND user_id = ? AND deleted_at = ''
	`, now, now, cleanID, userID); err != nil {
		return fmt.Errorf("falha ao remover mensagens da conversa Char AI: %w", err)
	}
	return tx.Commit()
}

// ListCharAIMessages returns active messages for a thread ordered chronologically.
// When limit <= 0, returns up to 500 recent messages sorted oldest-to-newest.
func (s *Store) ListCharAIMessages(ctx context.Context, userID, threadID string, limit int) ([]CharAIMessage, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, thread_id, user_id, role, content, model, meta_json, is_pinned, created_at, updated_at, deleted_at
		FROM (
			SELECT id, thread_id, user_id, role, content, model, meta_json, is_pinned, created_at, updated_at, deleted_at, rowid
			FROM charai_messages
			WHERE user_id = ? AND thread_id = ? AND deleted_at = ''
			ORDER BY created_at DESC, rowid DESC
			LIMIT ?
		) sub
		ORDER BY created_at ASC, rowid ASC
	`, userID, strings.TrimSpace(threadID), limit)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar mensagens Char AI: %w", err)
	}
	defer rows.Close()

	out := make([]CharAIMessage, 0)
	for rows.Next() {
		var m CharAIMessage
		var pinned int
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.UserID, &m.Role, &m.Content, &m.Model, &m.MetaJSON, &pinned, &m.CreatedAt, &m.UpdatedAt, &m.DeletedAt); err != nil {
			return nil, fmt.Errorf("falha ao ler mensagem Char AI: %w", err)
		}
		m.IsPinned = pinned != 0
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro ao iterar mensagens Char AI: %w", err)
	}
	return out, nil
}

// GetCharAIMessage fetches a single active message by thread and ID.
func (s *Store) GetCharAIMessage(ctx context.Context, userID, threadID, messageID string) (CharAIMessage, error) {
	var m CharAIMessage
	var pinned int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, thread_id, user_id, role, content, model, meta_json, is_pinned, created_at, updated_at, deleted_at
		FROM charai_messages
		WHERE user_id = ? AND thread_id = ? AND id = ? AND deleted_at = ''
	`, userID, strings.TrimSpace(threadID), strings.TrimSpace(messageID)).Scan(
		&m.ID, &m.ThreadID, &m.UserID, &m.Role, &m.Content, &m.Model, &m.MetaJSON, &pinned, &m.CreatedAt, &m.UpdatedAt, &m.DeletedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return CharAIMessage{}, domain.ErrNotFound
	}
	if err != nil {
		return CharAIMessage{}, fmt.Errorf("falha ao buscar mensagem Char AI: %w", err)
	}
	m.IsPinned = pinned != 0
	return m, nil
}

// UpdateCharAIMessageContent updates a message's text in-place without deleting following messages.
func (s *Store) UpdateCharAIMessageContent(ctx context.Context, userID, threadID, messageID, content string) (CharAIMessage, error) {
	clean := strings.TrimSpace(content)
	if clean == "" {
		return CharAIMessage{}, fmt.Errorf("conteúdo da mensagem não pode ser vazio")
	}
	now := formatTimeUTC(time.Now().UTC())
	res, err := s.db.ExecContext(ctx, `
		UPDATE charai_messages
		SET content = ?, updated_at = ?
		WHERE user_id = ? AND thread_id = ? AND id = ? AND deleted_at = ''
	`, clean, now, userID, strings.TrimSpace(threadID), strings.TrimSpace(messageID))
	if err != nil {
		return CharAIMessage{}, fmt.Errorf("falha ao editar mensagem Char AI: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return CharAIMessage{}, domain.ErrNotFound
	}
	return s.GetCharAIMessage(ctx, userID, threadID, messageID)
}

// ToggleCharAIMessagePin marks/unmarks a message as a pinned key memory.
func (s *Store) ToggleCharAIMessagePin(ctx context.Context, userID, threadID, messageID string, pinned bool) (CharAIMessage, error) {
	now := formatTimeUTC(time.Now().UTC())
	res, err := s.db.ExecContext(ctx, `
		UPDATE charai_messages
		SET is_pinned = ?, updated_at = ?
		WHERE user_id = ? AND thread_id = ? AND id = ? AND deleted_at = ''
	`, boolToInt(pinned), now, userID, strings.TrimSpace(threadID), strings.TrimSpace(messageID))
	if err != nil {
		return CharAIMessage{}, fmt.Errorf("falha ao fixar mensagem Char AI: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return CharAIMessage{}, domain.ErrNotFound
	}
	return s.GetCharAIMessage(ctx, userID, threadID, messageID)
}

// RewindAndEditCharAIMessage edits messageID and soft-deletes every active message strictly after it in the thread.
func (s *Store) RewindAndEditCharAIMessage(ctx context.Context, userID, threadID, messageID, newContent string) (CharAIMessage, int, error) {
	clean := strings.TrimSpace(newContent)
	if clean == "" {
		return CharAIMessage{}, 0, fmt.Errorf("conteúdo da mensagem não pode ser vazio")
	}
	cleanThread := strings.TrimSpace(threadID)
	cleanMsg := strings.TrimSpace(messageID)
	now := formatTimeUTC(time.Now().UTC())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CharAIMessage{}, 0, fmt.Errorf("falha ao iniciar transação rewind Char AI: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		targetRowID   int64
		targetCreated string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT rowid, created_at
		FROM charai_messages
		WHERE user_id = ? AND thread_id = ? AND id = ? AND deleted_at = ''
	`, userID, cleanThread, cleanMsg).Scan(&targetRowID, &targetCreated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CharAIMessage{}, 0, domain.ErrNotFound
		}
		return CharAIMessage{}, 0, fmt.Errorf("falha ao localizar mensagem para rewind: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE charai_messages
		SET content = ?, updated_at = ?
		WHERE user_id = ? AND thread_id = ? AND id = ? AND deleted_at = ''
	`, clean, now, userID, cleanThread, cleanMsg); err != nil {
		return CharAIMessage{}, 0, fmt.Errorf("falha ao atualizar mensagem editada: %w", err)
	}

	delRes, err := tx.ExecContext(ctx, `
		UPDATE charai_messages
		SET deleted_at = ?, updated_at = ?
		WHERE user_id = ? AND thread_id = ? AND deleted_at = ''
		  AND (created_at > ? OR (created_at = ? AND rowid > ?))
	`, now, now, userID, cleanThread, targetCreated, targetCreated, targetRowID)
	if err != nil {
		return CharAIMessage{}, 0, fmt.Errorf("falha ao descartar mensagens posteriores: %w", err)
	}
	deletedCount, _ := delRes.RowsAffected()

	if _, err := tx.ExecContext(ctx, `UPDATE charai_threads SET updated_at = ? WHERE id = ? AND user_id = ?`, now, cleanThread, userID); err != nil {
		return CharAIMessage{}, 0, fmt.Errorf("falha ao atualizar conversa após rewind: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return CharAIMessage{}, 0, fmt.Errorf("falha ao confirmar rewind Char AI: %w", err)
	}
	msg, err := s.GetCharAIMessage(ctx, userID, cleanThread, cleanMsg)
	return msg, int(deletedCount), err
}

// DeleteLastAssistantMessage soft-deletes the most recent active message if its role is 'assistant'.
func (s *Store) DeleteLastAssistantMessage(ctx context.Context, userID, threadID string) (bool, error) {
	cleanThread := strings.TrimSpace(threadID)
	var (
		lastID   string
		lastRole string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, role
		FROM charai_messages
		WHERE user_id = ? AND thread_id = ? AND deleted_at = ''
		ORDER BY created_at DESC, rowid DESC
		LIMIT 1
	`, userID, cleanThread).Scan(&lastID, &lastRole)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("falha ao buscar última mensagem Char AI: %w", err)
	}
	if lastRole != "assistant" {
		return false, nil
	}
	now := formatTimeUTC(time.Now().UTC())
	if _, err := s.db.ExecContext(ctx, `
		UPDATE charai_messages SET deleted_at = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND thread_id = ?
	`, now, now, lastID, userID, cleanThread); err != nil {
		return false, fmt.Errorf("falha ao descartar última resposta Char AI: %w", err)
	}
	return true, nil
}

// AppendCharAIMessage stores a new message locally and bumps the parent thread's updated_at timestamp.
// If the thread is still titled "Nova conversa" and role == "user", the title is auto-derived from the message.
func (s *Store) AppendCharAIMessage(ctx context.Context, userID, threadID, role, content, model, metaJSON string) (CharAIMessage, error) {
	cleanRole := strings.ToLower(strings.TrimSpace(role))
	if cleanRole != "user" && cleanRole != "assistant" {
		return CharAIMessage{}, fmt.Errorf("papel de mensagem inválido: %q", role)
	}
	if strings.TrimSpace(metaJSON) == "" {
		metaJSON = "{}"
	}
	cleanThreadID := strings.TrimSpace(threadID)
	now := formatTimeUTC(time.Now().UTC())
	msg := CharAIMessage{
		ID:        newUUID(),
		ThreadID:  cleanThreadID,
		UserID:    userID,
		Role:      cleanRole,
		Content:   content,
		Model:     strings.TrimSpace(model),
		MetaJSON:  metaJSON,
		IsPinned:  false,
		CreatedAt: now,
		UpdatedAt: now,
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CharAIMessage{}, fmt.Errorf("falha ao iniciar transação de mensagem Char AI: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var curTitle string
	if err := tx.QueryRowContext(ctx, `
		SELECT title FROM charai_threads WHERE id = ? AND user_id = ? AND deleted_at = ''
	`, cleanThreadID, userID).Scan(&curTitle); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CharAIMessage{}, domain.ErrNotFound
		}
		return CharAIMessage{}, fmt.Errorf("falha ao validar conversa Char AI: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO charai_messages (id, thread_id, user_id, role, content, model, meta_json, is_pinned, created_at, updated_at, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?, '')
	`, msg.ID, msg.ThreadID, msg.UserID, msg.Role, msg.Content, msg.Model, msg.MetaJSON, msg.CreatedAt, msg.UpdatedAt); err != nil {
		return CharAIMessage{}, fmt.Errorf("falha ao gravar mensagem Char AI: %w", err)
	}

	if cleanRole == "user" && (curTitle == "" || curTitle == "Nova conversa") {
		nextTitle := truncateRunes(strings.ReplaceAll(content, "\n", " "), 48)
		if nextTitle != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE charai_threads SET title = ?, updated_at = ? WHERE id = ? AND user_id = ?`, nextTitle, now, cleanThreadID, userID); err != nil {
				return CharAIMessage{}, fmt.Errorf("falha ao atualizar título da conversa Char AI: %w", err)
			}
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE charai_threads SET updated_at = ? WHERE id = ? AND user_id = ?`, now, cleanThreadID, userID); err != nil {
			return CharAIMessage{}, fmt.Errorf("falha ao atualizar timestamp da conversa Char AI: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return CharAIMessage{}, fmt.Errorf("falha ao confirmar mensagem Char AI: %w", err)
	}
	return msg, nil
}
