package main

import (
	"context"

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

// APIStore abstracts SQLite/PostgreSQL queries for HTTP handlers and testability.
type APIStore interface {
	CatalogStore
	SRSStore
	EnrichStore
}

type pgStore struct {
	pool *pgxpool.Pool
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
