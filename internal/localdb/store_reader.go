package localdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func (s *Store) ListReaderTexts(ctx context.Context, userID string, limit int) ([]supabase.SavedReaderText, error) {
	items, err := s.listLearningItems(ctx, userID)
	if err != nil {
		return nil, err
	}
	return items.ReaderTexts(limit)
}

func (s *Store) GetReaderText(ctx context.Context, userID, id string) (supabase.SavedReaderText, error) {
	item := supabase.LearningItem{ID: strings.TrimSpace(id)}
	var updated, data string
	err := s.db.QueryRowContext(ctx, `
		SELECT updated_at, data FROM learning_items
		WHERE user_id = ? AND kind = 'reader_text' AND item_id = ? AND deleted = 0
	`, userID, item.ID).Scan(&updated, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return supabase.SavedReaderText{}, domain.ErrNotFound
	}
	if err != nil {
		return supabase.SavedReaderText{}, fmt.Errorf("falha ao ler texto do leitor: %w", err)
	}
	item.UpdatedAt, item.Data = parseTimeUTC(updated), json.RawMessage(data)
	return item.ReaderText()
}

func (s *Store) SaveReaderText(ctx context.Context, userID, id, title, content string) (supabase.SavedReaderText, error) {
	item, err := supabase.NewReaderItem(userID, id, title, content)
	if err != nil {
		return supabase.SavedReaderText{}, err
	}
	item, err = s.saveLearningItem(ctx, item)
	if err != nil {
		return supabase.SavedReaderText{}, err
	}
	return item.ReaderText()
}

func (s *Store) DeleteReaderText(ctx context.Context, userID, id string) error {
	_, err := s.saveLearningItem(ctx, supabase.NewLearningDeletion(userID, supabase.LearningReaderText, strings.TrimSpace(id)))
	return err
}
