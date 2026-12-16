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
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// ListReaderTexts lists saved local reading passages for the i+1 Graded Reader.
func (s *Store) ListReaderTexts(ctx context.Context, userID string, limit int) ([]supabase.SavedReaderText, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title, content, updated_at
		FROM reader_texts
		WHERE user_id = ?
		ORDER BY updated_at DESC
		LIMIT ?
	`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar textos do leitor: %w", err)
	}
	defer rows.Close()

	var out []supabase.SavedReaderText
	for rows.Next() {
		var item supabase.SavedReaderText
		var updatedStr string
		if err := rows.Scan(&item.ID, &item.Title, &item.Content, &updatedStr); err != nil {
			return nil, err
		}
		item.CharCount = utf8.RuneCountInString(item.Content)
		item.Preview = buildReaderPreview(item.Content)
		item.UpdatedAt = parseTimeUTC(updatedStr)
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetReaderText fetches a single saved reading passage by ID.
func (s *Store) GetReaderText(ctx context.Context, userID, textID string) (supabase.SavedReaderText, error) {
	var item supabase.SavedReaderText
	var updatedStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, title, content, updated_at
		FROM reader_texts
		WHERE user_id = ? AND id = ?
	`, userID, strings.TrimSpace(textID)).Scan(&item.ID, &item.Title, &item.Content, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return item, domain.ErrNotFound
	}
	if err != nil {
		return item, fmt.Errorf("falha ao ler texto do leitor: %w", err)
	}
	item.CharCount = utf8.RuneCountInString(item.Content)
	item.Preview = buildReaderPreview(item.Content)
	item.UpdatedAt = parseTimeUTC(updatedStr)
	return item, nil
}

// SaveReaderText creates or updates a local reading passage in SQLite.
func (s *Store) SaveReaderText(ctx context.Context, userID, textID, title, content string) (supabase.SavedReaderText, error) {
	var item supabase.SavedReaderText
	cleanContent := strings.TrimSpace(content)
	if cleanContent == "" {
		return item, fmt.Errorf("%w: texto não pode ser vazio", domain.ErrInvalidInput)
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = buildReaderTitleFallback(cleanContent)
	}
	id := strings.TrimSpace(textID)
	if id == "" {
		id = newUUID()
	}
	now := time.Now().UTC()
	nowStr := formatTimeUTC(now)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO reader_texts (id, user_id, title, content, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title      = excluded.title,
			content    = excluded.content,
			updated_at = excluded.updated_at
		WHERE reader_texts.user_id = excluded.user_id
	`, id, userID, cleanTitle, cleanContent, nowStr, nowStr)
	if err != nil {
		return item, fmt.Errorf("falha ao salvar texto do leitor: %w", err)
	}

	return supabase.SavedReaderText{
		ID:        id,
		Title:     cleanTitle,
		Content:   cleanContent,
		Preview:   buildReaderPreview(cleanContent),
		CharCount: utf8.RuneCountInString(cleanContent),
		UpdatedAt: now,
	}, nil
}

// DeleteReaderText removes a locally saved reading passage.
func (s *Store) DeleteReaderText(ctx context.Context, userID, textID string) error {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM reader_texts
		WHERE user_id = ? AND id = ?
	`, userID, strings.TrimSpace(textID))
	if err != nil {
		return fmt.Errorf("falha ao remover texto do leitor: %w", err)
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func buildReaderPreview(content string) string {
	s := strings.Join(strings.Fields(content), " ")
	runes := []rune(s)
	if len(runes) > 48 {
		return string(runes[:48]) + "…"
	}
	return s
}

func buildReaderTitleFallback(content string) string {
	s := strings.Join(strings.Fields(content), " ")
	runes := []rune(s)
	if len(runes) > 18 {
		return string(runes[:18]) + "…"
	}
	if len(runes) == 0 {
		return "Texto salvo"
	}
	return s
}
