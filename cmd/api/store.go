package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/srs"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// SyncController abstracts background SQLite <-> Supabase sync status and triggers.
type SyncController interface {
	Status() localdb.SyncStatus
	SyncNow(ctx context.Context) error
	Trigger()
}

// CatalogStore abstracts Hanzi, Vocab, and lexical mining queries.
type CatalogStore interface {
	GetHanziDetail(ctx context.Context, userID, literal string) (supabase.HanziDetail, error)
	LoadUserKnownSnapshot(ctx context.Context, userID string) (*dictionary.UserKnownSnapshot, error)
	MineHanzi(ctx context.Context, userID string, req supabase.MineHanziRequest, fallback *domain.Hanzi) (supabase.MineHanziResult, error)
	MineVocab(ctx context.Context, userID string, req supabase.MineVocabRequest, engine *dictionary.Engine) (supabase.MineVocabResult, error)
}

// SRSStore abstracts user settings, FSRS study scheduling, and collection queries.
type SRSStore interface {
	GetUserSettings(ctx context.Context, userID string) (domain.UserSettings, error)
	UpdateUserSettings(ctx context.Context, userID string, s domain.UserSettings) error
	GetDashboardStats(ctx context.Context, userID string) (supabase.DashboardStats, error)
	GetNextStudyCard(ctx context.Context, userID, mode string, engine *dictionary.Engine) (*supabase.StudyCard, error)
	SubmitCardReview(ctx context.Context, userID, cardID string, rating srs.Rating, durationMs int32) (domain.Card, error)
	UnlockHSKBatch(ctx context.Context, userID string, hskLevel int16, target string, batchSize int) (int, int, error)
	ListUserCards(ctx context.Context, userID, search, filter string, limit int) ([]supabase.CollectionItem, error)
	DeleteCard(ctx context.Context, userID, cardID string) (string, error)
}

// EnrichStore abstracts confusable Hanzi pairs, Tatoeba i+1 examples, and Kangxi radicals.
type EnrichStore interface {
	LoadConfusablesMap(ctx context.Context, userID string) (map[string][]dictionary.ConfusableHint, error)
	GetConfusablesForHanzi(ctx context.Context, userID, literal string) ([]dictionary.ConfusableHint, error)
	AddUserConfusable(ctx context.Context, userID, hanziA, hanziB, notePT string) error
	FindIPlusOneSentences(ctx context.Context, targetText string, known *dictionary.UserKnownSnapshot, limit int) ([]supabase.ExampleSentence, error)
	ListGameSentences(ctx context.Context, known *dictionary.UserKnownSnapshot, limit int) ([]supabase.ExampleSentence, error)
	ListRadicals(ctx context.Context, userID, search string, strokeFilter int) ([]supabase.RadicalSummary, error)
	GetRadicalDetail(ctx context.Context, userID, radicalChar string) (supabase.RadicalDetail, error)
	UnlockRadicalHanzi(ctx context.Context, userID, radicalChar string, batchSize int) (int, error)
}

// ReaderStore abstracts local reading passages for the i+1 Graded Reader.
type ReaderStore interface {
	ListReaderTexts(ctx context.Context, userID string, limit int) ([]supabase.SavedReaderText, error)
	GetReaderText(ctx context.Context, userID, textID string) (supabase.SavedReaderText, error)
	SaveReaderText(ctx context.Context, userID, textID, title, content string) (supabase.SavedReaderText, error)
	DeleteReaderText(ctx context.Context, userID, textID string) error
}

// GameStore abstracts progressive sentence journey history and user-supplied game sentences.
type GameStore interface {
	GetGameProgressSummary(ctx context.Context, userID string) (supabase.GameProgressSummary, error)
	RecordGameSentenceResult(ctx context.Context, userID, sentenceKey, challengeType string, correct bool) (supabase.GameProgressSummary, error)
	ListCustomGameSentences(ctx context.Context, userID string, limit int) ([]supabase.CustomGameSentence, error)
	AddCustomGameSentence(ctx context.Context, userID, chineseText, pinyinText, translationPT, sourceNote string) (supabase.CustomGameSentence, error)
	DeleteCustomGameSentence(ctx context.Context, userID, id string) error
	ListProgressiveGameCandidates(ctx context.Context, userID string, known *dictionary.UserKnownSnapshot, track string, limit int) ([]supabase.GameCandidateSentence, error)
}

// APIStore abstracts SQLite/PostgreSQL queries for HTTP handlers and testability.
type APIStore interface {
	CatalogStore
	SRSStore
	EnrichStore
	ReaderStore
	GameStore
}

type pgStore struct {
	pool           *pgxpool.Pool
	readerMu       sync.Mutex
	readerTexts    []supabase.SavedReaderText
	gameMu         sync.Mutex
	gameProgress   map[string]supabase.SentenceProgressRecord
	customGameSent []supabase.CustomGameSentence
}

func (s *pgStore) GetHanziDetail(ctx context.Context, userID, literal string) (supabase.HanziDetail, error) {
	return supabase.GetHanziDetail(ctx, s.pool, userID, literal)
}

func (s *pgStore) LoadUserKnownSnapshot(ctx context.Context, userID string) (*dictionary.UserKnownSnapshot, error) {
	return supabase.LoadUserKnownSnapshot(ctx, s.pool, userID)
}

func (s *pgStore) MineHanzi(ctx context.Context, userID string, req supabase.MineHanziRequest, fallback *domain.Hanzi) (supabase.MineHanziResult, error) {
	return supabase.MineHanzi(ctx, s.pool, userID, req, fallback)
}

func (s *pgStore) MineVocab(ctx context.Context, userID string, req supabase.MineVocabRequest, engine *dictionary.Engine) (supabase.MineVocabResult, error) {
	return supabase.MineVocab(ctx, s.pool, userID, req, engine)
}

func (s *pgStore) GetUserSettings(ctx context.Context, userID string) (domain.UserSettings, error) {
	return supabase.GetUserSettings(ctx, s.pool, userID)
}

func (s *pgStore) UpdateUserSettings(ctx context.Context, userID string, cfg domain.UserSettings) error {
	return supabase.UpdateUserSettings(ctx, s.pool, userID, cfg)
}

func (s *pgStore) GetDashboardStats(ctx context.Context, userID string) (supabase.DashboardStats, error) {
	return supabase.GetDashboardStats(ctx, s.pool, userID)
}

func (s *pgStore) GetNextStudyCard(ctx context.Context, userID, mode string, engine *dictionary.Engine) (*supabase.StudyCard, error) {
	return supabase.GetNextStudyCard(ctx, s.pool, userID, mode, engine)
}

func (s *pgStore) SubmitCardReview(ctx context.Context, userID, cardID string, rating srs.Rating, durationMs int32) (domain.Card, error) {
	return supabase.SubmitCardReview(ctx, s.pool, userID, cardID, rating, durationMs)
}

func (s *pgStore) UnlockHSKBatch(ctx context.Context, userID string, hskLevel int16, target string, batchSize int) (int, int, error) {
	return supabase.UnlockHSKBatch(ctx, s.pool, userID, hskLevel, target, batchSize)
}

func (s *pgStore) ListUserCards(ctx context.Context, userID, search, filter string, limit int) ([]supabase.CollectionItem, error) {
	return supabase.ListUserCards(ctx, s.pool, userID, search, filter, limit)
}

func (s *pgStore) DeleteCard(ctx context.Context, userID, cardID string) (string, error) {
	return supabase.DeleteCard(ctx, s.pool, userID, cardID)
}

func (s *pgStore) LoadConfusablesMap(ctx context.Context, userID string) (map[string][]dictionary.ConfusableHint, error) {
	return supabase.LoadConfusablesMap(ctx, s.pool, userID)
}

func (s *pgStore) GetConfusablesForHanzi(ctx context.Context, userID, literal string) ([]dictionary.ConfusableHint, error) {
	return supabase.GetConfusablesForHanzi(ctx, s.pool, userID, literal)
}

func (s *pgStore) AddUserConfusable(ctx context.Context, userID, hanziA, hanziB, notePT string) error {
	return supabase.AddUserConfusable(ctx, s.pool, userID, hanziA, hanziB, notePT)
}

func (s *pgStore) FindIPlusOneSentences(ctx context.Context, targetText string, known *dictionary.UserKnownSnapshot, limit int) ([]supabase.ExampleSentence, error) {
	return supabase.FindIPlusOneSentences(ctx, s.pool, targetText, known, limit)
}

func (s *pgStore) ListGameSentences(ctx context.Context, known *dictionary.UserKnownSnapshot, limit int) ([]supabase.ExampleSentence, error) {
	return supabase.ListGameSentences(ctx, s.pool, known, limit)
}

func (s *pgStore) ListRadicals(ctx context.Context, userID, search string, strokeFilter int) ([]supabase.RadicalSummary, error) {
	return supabase.ListRadicals(ctx, s.pool, userID, search, strokeFilter)
}

func (s *pgStore) GetRadicalDetail(ctx context.Context, userID, radicalChar string) (supabase.RadicalDetail, error) {
	return supabase.GetRadicalDetail(ctx, s.pool, userID, radicalChar)
}

func (s *pgStore) UnlockRadicalHanzi(ctx context.Context, userID, radicalChar string, batchSize int) (int, error) {
	return supabase.UnlockRadicalHanzi(ctx, s.pool, userID, radicalChar, batchSize)
}

func (s *pgStore) ListReaderTexts(_ context.Context, _ string, limit int) ([]supabase.SavedReaderText, error) {
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	if limit <= 0 || limit > len(s.readerTexts) {
		limit = len(s.readerTexts)
	}
	out := make([]supabase.SavedReaderText, limit)
	copy(out, s.readerTexts[:limit])
	return out, nil
}

func (s *pgStore) GetReaderText(_ context.Context, _, textID string) (supabase.SavedReaderText, error) {
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	for _, it := range s.readerTexts {
		if it.ID == textID {
			return it, nil
		}
	}
	return supabase.SavedReaderText{}, domain.ErrNotFound
}

func (s *pgStore) SaveReaderText(_ context.Context, _, textID, title, content string) (supabase.SavedReaderText, error) {
	clean := strings.TrimSpace(content)
	if clean == "" {
		return supabase.SavedReaderText{}, fmt.Errorf("%w: texto não pode ser vazio", domain.ErrInvalidInput)
	}
	t := strings.TrimSpace(title)
	if t == "" {
		t = "Texto salvo"
	}
	id := strings.TrimSpace(textID)
	if id == "" {
		var b [16]byte
		_, _ = rand.Read(b[:])
		id = fmt.Sprintf("%x", b[:])
	}
	item := supabase.SavedReaderText{
		ID:        id,
		Title:     t,
		Content:   clean,
		CharCount: utf8.RuneCountInString(clean),
		UpdatedAt: time.Now(),
	}
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	for i := range s.readerTexts {
		if s.readerTexts[i].ID == id {
			s.readerTexts[i] = item
			return item, nil
		}
	}
	s.readerTexts = append([]supabase.SavedReaderText{item}, s.readerTexts...)
	return item, nil
}

func (s *pgStore) DeleteReaderText(_ context.Context, _, textID string) error {
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	for i := range s.readerTexts {
		if s.readerTexts[i].ID == textID {
			s.readerTexts = append(s.readerTexts[:i], s.readerTexts[i+1:]...)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (s *pgStore) GetGameProgressSummary(_ context.Context, _ string) (supabase.GameProgressSummary, error) {
	s.gameMu.Lock()
	defer s.gameMu.Unlock()
	return computeMemGameSummary(s.gameProgress, len(s.customGameSent)), nil
}

func (s *pgStore) RecordGameSentenceResult(_ context.Context, _, sentenceKey, challengeType string, correct bool) (supabase.GameProgressSummary, error) {
	s.gameMu.Lock()
	defer s.gameMu.Unlock()
	if s.gameProgress == nil {
		s.gameProgress = make(map[string]supabase.SentenceProgressRecord)
	}
	rec := s.gameProgress[sentenceKey]
	rec.SentenceKey = sentenceKey
	rec.SeenCount++
	if correct {
		rec.PassCount++
		tier := 1
		if challengeType == "typing" || challengeType == "cloze" {
			tier = 2
		}
		if tier > rec.MasteryTier {
			rec.MasteryTier = tier
		}
	} else {
		rec.FailCount++
	}
	rec.LastSeenAt = time.Now().UTC()
	s.gameProgress[sentenceKey] = rec
	return computeMemGameSummary(s.gameProgress, len(s.customGameSent)), nil
}

func (s *pgStore) ListCustomGameSentences(_ context.Context, _ string, limit int) ([]supabase.CustomGameSentence, error) {
	s.gameMu.Lock()
	defer s.gameMu.Unlock()
	if limit <= 0 || limit > len(s.customGameSent) {
		limit = len(s.customGameSent)
	}
	out := make([]supabase.CustomGameSentence, limit)
	copy(out, s.customGameSent[:limit])
	return out, nil
}

func (s *pgStore) AddCustomGameSentence(_ context.Context, _, chineseText, pinyinText, translationPT, sourceNote string) (supabase.CustomGameSentence, error) {
	zh := strings.TrimSpace(chineseText)
	if len(domain.ExtractHanziRunes(zh)) < 2 {
		return supabase.CustomGameSentence{}, fmt.Errorf("%w: informe uma frase com pelo menos 2 Hanzi", domain.ErrInvalidInput)
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	item := supabase.CustomGameSentence{
		ID:            fmt.Sprintf("%x", b[:]),
		ChineseText:   zh,
		PinyinText:    strings.TrimSpace(pinyinText),
		TranslationPT: strings.TrimSpace(translationPT),
		SourceNote:    strings.TrimSpace(sourceNote),
		CreatedAt:     time.Now().UTC(),
	}
	s.gameMu.Lock()
	s.customGameSent = append([]supabase.CustomGameSentence{item}, s.customGameSent...)
	s.gameMu.Unlock()
	return item, nil
}

func (s *pgStore) DeleteCustomGameSentence(_ context.Context, _, id string) error {
	s.gameMu.Lock()
	defer s.gameMu.Unlock()
	for i := range s.customGameSent {
		if s.customGameSent[i].ID == id {
			s.customGameSent = append(s.customGameSent[:i], s.customGameSent[i+1:]...)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (s *pgStore) ListProgressiveGameCandidates(ctx context.Context, _ string, known *dictionary.UserKnownSnapshot, track string, limit int) ([]supabase.GameCandidateSentence, error) {
	s.gameMu.Lock()
	customCopy := append([]supabase.CustomGameSentence(nil), s.customGameSent...)
	progCopy := make(map[string]supabase.SentenceProgressRecord, len(s.gameProgress))
	for k, v := range s.gameProgress {
		progCopy[k] = v
	}
	s.gameMu.Unlock()

	var out []supabase.GameCandidateSentence
	for _, c := range customCopy {
		key := "custom:" + c.ID
		out = append(out, supabase.GameCandidateSentence{
			ExampleSentence: supabase.ExampleSentence{
				ChineseText:   c.ChineseText,
				PinyinText:    c.PinyinText,
				TranslationPT: c.TranslationPT,
			},
			SentenceKey: key,
			Source:      "custom",
			SourceNote:  c.SourceNote,
			Progress:    progCopy[key],
		})
	}
	if track == "custom" {
		return out, nil
	}
	pgList, err := supabase.ListGameSentences(ctx, s.pool, known, 40)
	if err != nil {
		return out, err
	}
	for _, ex := range pgList {
		key := fmt.Sprintf("tat:%d", ex.TatoebaID)
		out = append(out, supabase.GameCandidateSentence{
			ExampleSentence: ex,
			SentenceKey:     key,
			Source:          "tatoeba",
			Progress:        progCopy[key],
		})
	}
	return out, nil
}

func computeMemGameSummary(prog map[string]supabase.SentenceProgressRecord, customCount int) supabase.GameProgressSummary {
	totalXP, mastered := 0, 0
	for _, rec := range prog {
		totalXP += rec.PassCount*25 + rec.MasteryTier*15
		if rec.PassCount > 0 {
			mastered++
		}
	}
	return supabase.GameProgressSummary{
		Level:         1 + (totalXP / 250),
		TotalXP:       totalXP,
		LevelXP:       totalXP % 250,
		NextLevelXP:   250,
		MasteredCount: mastered,
		SeenCount:     len(prog),
		CustomCount:   customCount,
	}
}

type postgresSyncStatusOnly struct{}

func (postgresSyncStatusOnly) Status() localdb.SyncStatus {
	return localdb.SyncStatus{
		Mode:   "postgres",
		Online: true,
		State:  "synced",
	}
}

func (postgresSyncStatusOnly) SyncNow(context.Context) error { return nil }
func (postgresSyncStatusOnly) Trigger()                      {}
