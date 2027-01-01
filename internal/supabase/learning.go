package supabase

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

const (
	LearningReaderText      = "reader_text"
	LearningCustomSentence  = "custom_sentence"
	LearningGameProgress    = "game_progress"
	LearningGrammarLesson   = "grammar_lesson"
	LearningGrammarProgress = "grammar_progress"
	LearningMediaTrack      = "media_track"
)

// LearningItem is the wire format shared by the desktop outbox and the PWA.
type LearningItem struct {
	UserID    string          `json:"user_id,omitempty"`
	Kind      string          `json:"kind"`
	ID        string          `json:"item_id"`
	Revision  string          `json:"revision"`
	UpdatedAt time.Time       `json:"updated_at"`
	Deleted   bool            `json:"deleted"`
	Data      json.RawMessage `json:"data"`
}

func newLearningItem(userID, kind, id string) LearningItem {
	if id == "" {
		id = uuid.NewString()
	}
	return LearningItem{
		UserID: userID, Kind: kind, ID: id, Revision: uuid.NewString(),
		UpdatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
}

func (item LearningItem) PutAfter(previous time.Time) LearningItem {
	if !item.UpdatedAt.After(previous) {
		item.UpdatedAt = previous.Add(time.Millisecond)
	}
	return item
}

func NewLearningDeletion(userID, kind, id string) LearningItem {
	item := newLearningItem(userID, kind, id)
	item.Deleted = true
	item.Data = json.RawMessage("{}")
	return item
}

type readerTextData struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

func NewReaderItem(userID, id, title, content string) (LearningItem, error) {
	data := readerTextData{Title: strings.TrimSpace(title), Content: strings.TrimSpace(content)}
	if data.Content == "" {
		return LearningItem{}, fmt.Errorf("%w: texto não pode ser vazio", domain.ErrInvalidInput)
	}
	if data.Title == "" {
		data.Title = textExcerpt(data.Content, 18)
	}
	item := newLearningItem(userID, LearningReaderText, strings.TrimSpace(id))
	raw, err := json.Marshal(data)
	item.Data = raw
	return item, err
}

func (item LearningItem) ReaderText() (SavedReaderText, error) {
	var data readerTextData
	if err := json.Unmarshal(item.Data, &data); err != nil {
		return SavedReaderText{}, fmt.Errorf("falha ao ler texto salvo %s: %w", item.ID, err)
	}
	return SavedReaderText{
		ID: item.ID, Title: data.Title, Content: data.Content, UpdatedAt: item.UpdatedAt,
		Preview: textExcerpt(data.Content, 48), CharCount: utf8.RuneCountInString(data.Content),
	}, nil
}

func textExcerpt(content string, count int) string {
	runes := []rune(strings.Join(strings.Fields(content), " "))
	if len(runes) <= count {
		return string(runes)
	}
	return string(runes[:count]) + "…"
}

func NewCustomSentenceItem(userID, chineseText, pinyinText, translationPT, sourceNote string) (LearningItem, error) {
	chineseText = strings.TrimSpace(chineseText)
	if len(domain.ExtractHanziRunes(chineseText)) < 2 {
		return LearningItem{}, fmt.Errorf("%w: informe uma frase com pelo menos 2 Hanzi", domain.ErrInvalidInput)
	}
	if utf8.RuneCountInString(chineseText) > 120 {
		return LearningItem{}, fmt.Errorf("%w: frase muito longa (máximo 120 caracteres)", domain.ErrInvalidInput)
	}
	item := newLearningItem(userID, LearningCustomSentence, "")
	raw, err := json.Marshal(CustomGameSentence{
		ID: item.ID, ChineseText: chineseText, PinyinText: strings.TrimSpace(pinyinText),
		TranslationPT: strings.TrimSpace(translationPT), SourceNote: strings.TrimSpace(sourceNote),
		CreatedAt: item.UpdatedAt,
	})
	item.Data = raw
	return item, err
}

func (item LearningItem) CustomSentence() (CustomGameSentence, error) {
	var sentence CustomGameSentence
	if err := json.Unmarshal(item.Data, &sentence); err != nil {
		return sentence, fmt.Errorf("falha ao ler frase própria %s: %w", item.ID, err)
	}
	sentence.ID = item.ID
	if sentence.CreatedAt.IsZero() {
		sentence.CreatedAt = item.UpdatedAt
	}
	return sentence, nil
}

// GameProgressData carries cumulative attempts for one sentence on one device.
type GameProgressData struct {
	SentenceKey  string `json:"sentence_key"`
	SeenCount    int    `json:"seen_count"`
	PassCount    int    `json:"pass_count"`
	FailCount    int    `json:"fail_count"`
	MasteryTier  int    `json:"mastery_tier"`
	XPAdjustment int    `json:"xp_adjustment,omitempty"`
}

func NewGameProgressItem(userID, replicaID string, data GameProgressData) (LearningItem, error) {
	item := newLearningItem(userID, LearningGameProgress, replicaID+"/"+data.SentenceKey)
	raw, err := json.Marshal(data)
	item.Data = raw
	return item, err
}

func (p *GameProgressData) AddResult(challenge string, correct bool) {
	p.SeenCount++
	if !correct {
		p.FailCount++
		return
	}
	p.PassCount++
	tier := 1
	if challenge == "typing" || challenge == "cloze" {
		tier = 2
	}
	p.MasteryTier = max(p.MasteryTier, tier)
}

// LearningItems is a snapshot of the compact persisted records for one user.
type LearningItems []LearningItem

func (items LearningItems) ReaderTexts(limit int) ([]SavedReaderText, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var texts []SavedReaderText
	for _, item := range items {
		if item.Kind == LearningReaderText && !item.Deleted {
			text, err := item.ReaderText()
			if err != nil {
				return nil, err
			}
			texts = append(texts, text)
		}
	}
	sort.SliceStable(texts, func(i, j int) bool { return texts[i].UpdatedAt.After(texts[j].UpdatedAt) })
	return texts[:min(len(texts), limit)], nil
}

func (items LearningItems) CustomSentences(limit int) ([]CustomGameSentence, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var sentences []CustomGameSentence
	for _, item := range items {
		if item.Kind == LearningCustomSentence && !item.Deleted {
			sentence, err := item.CustomSentence()
			if err != nil {
				return nil, err
			}
			sentences = append(sentences, sentence)
		}
	}
	sort.SliceStable(sentences, func(i, j int) bool { return sentences[i].CreatedAt.After(sentences[j].CreatedAt) })
	return sentences[:min(len(sentences), limit)], nil
}

func (items LearningItems) Progress() (map[string]SentenceProgressRecord, GameProgressSummary, error) {
	progress := make(map[string]SentenceProgressRecord)
	xp, custom := 0, 0
	for _, item := range items {
		switch item.Kind {
		case LearningCustomSentence:
			if !item.Deleted {
				custom++
			}
		case LearningGameProgress:
			var data GameProgressData
			if err := json.Unmarshal(item.Data, &data); err != nil {
				return nil, GameProgressSummary{}, fmt.Errorf("falha ao ler progresso %s: %w", item.ID, err)
			}
			xp += data.XPAdjustment
			if data.SeenCount == 0 {
				continue
			}
			rec := progress[data.SentenceKey]
			rec.SentenceKey = data.SentenceKey
			rec.SeenCount += data.SeenCount
			rec.PassCount += data.PassCount
			rec.FailCount += data.FailCount
			rec.MasteryTier = max(rec.MasteryTier, data.MasteryTier)
			if item.UpdatedAt.After(rec.LastSeenAt) {
				rec.LastSeenAt = item.UpdatedAt
			}
			progress[rec.SentenceKey] = rec
		}
	}
	return progress, SummarizeGameProgress(progress, custom, xp), nil
}

func SummarizeGameProgress(progress map[string]SentenceProgressRecord, custom, xp int) GameProgressSummary {
	mastered := 0
	for _, rec := range progress {
		xp += rec.PassCount*25 + rec.MasteryTier*15
		if rec.PassCount > 0 {
			mastered++
		}
	}
	xp = max(0, xp)
	return GameProgressSummary{
		Level: 1 + xp/250, LevelXP: xp % 250, TotalXP: xp, NextLevelXP: 250,
		MasteredCount: mastered, SeenCount: len(progress), CustomCount: custom,
	}
}

func ListLearningItems(ctx context.Context, pool *pgxpool.Pool, userID string) (LearningItems, error) {
	if userID == "" {
		return nil, nil
	}
	rows, err := pool.Query(ctx, `
		SELECT kind, item_id, revision::text, updated_at, deleted, data
		FROM public.learning_items WHERE user_id = $1::uuid
		ORDER BY kind, item_id
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar biblioteca sincronizada: %w", err)
	}
	defer rows.Close()
	var items LearningItems
	for rows.Next() {
		item := LearningItem{UserID: userID}
		if err := rows.Scan(&item.Kind, &item.ID, &item.Revision, &item.UpdatedAt, &item.Deleted, &item.Data); err != nil {
			return nil, fmt.Errorf("falha ao ler biblioteca sincronizada: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("falha ao percorrer biblioteca sincronizada: %w", err)
	}
	return items, nil
}

func ApplyLearningItem(ctx context.Context, pool *pgxpool.Pool, item LearningItem) error {
	_, err := pool.Exec(ctx, `SELECT public.apply_learning_items($1::uuid, $2::jsonb)`, item.UserID, []LearningItem{item})
	if err != nil {
		return fmt.Errorf("falha ao gravar %s %s no Supabase: %w", item.Kind, item.ID, err)
	}
	return nil
}

func RecordGameAttempt(ctx context.Context, pool *pgxpool.Pool, userID, key, challenge string, correct bool) error {
	if utf8.RuneCountInString(key) > 150 {
		return fmt.Errorf("%w: chave de frase muito longa", domain.ErrInvalidInput)
	}
	data := GameProgressData{SentenceKey: key}
	data.AddResult(challenge, correct)
	item, err := NewGameProgressItem(userID, "postgres", data)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO public.learning_items AS old (user_id, kind, item_id, revision, updated_at, deleted, data)
		VALUES ($1::uuid, 'game_progress', $2, $3::uuid, $4, false, $5::jsonb)
		ON CONFLICT (user_id, kind, item_id) DO UPDATE SET
		    revision = excluded.revision,
		    updated_at = GREATEST(excluded.updated_at, old.updated_at + interval '1 millisecond'),
		    data = jsonb_build_object(
		        'sentence_key', excluded.data->>'sentence_key',
		        'seen_count', (old.data->>'seen_count')::int + 1,
		        'pass_count', (old.data->>'pass_count')::int + (excluded.data->>'pass_count')::int,
		        'fail_count', (old.data->>'fail_count')::int + (excluded.data->>'fail_count')::int,
		        'mastery_tier', GREATEST((old.data->>'mastery_tier')::int, (excluded.data->>'mastery_tier')::int))
	`, item.UserID, item.ID, item.Revision, item.UpdatedAt, item.Data)
	if err != nil {
		return fmt.Errorf("falha ao registrar a tentativa no Supabase: %w", err)
	}
	return nil
}
