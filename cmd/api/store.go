package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/grammar"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/media"
	"github.com/rubuska/mandarim-lab/internal/srs"
	"github.com/rubuska/mandarim-lab/internal/supabase"
)

// SyncController abstracts background SQLite <-> Supabase sync status and triggers.
type SyncController interface {
	Status(context.Context) localdb.SyncStatus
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
	GetNextStudyCard(ctx context.Context, userID, mode string, engine *dictionary.Engine, skip ...string) (*supabase.StudyCard, error)
	SubmitCardReview(ctx context.Context, userID, cardID string, rating srs.Rating, durationMs int32, attempts ...domain.ReviewAttempt) (domain.Card, error)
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

// CharAIStore abstracts local-only persistence for Char AI personas, threads, and messages.
// It is intentionally separate from APIStore so PostgreSQL sync is unaffected.
type CharAIStore interface {
	ListCharAIPersonas(ctx context.Context, userID, defaultUserName string) ([]localdb.CharAIPersona, error)
	GetCharAIPersona(ctx context.Context, userID, id string) (localdb.CharAIPersona, error)
	SaveCharAIPersona(ctx context.Context, userID string, p localdb.CharAIPersona) (localdb.CharAIPersona, error)
	DeleteCharAIPersona(ctx context.Context, userID, id string) error
	ListCharAIThreads(ctx context.Context, userID string, limit int) ([]localdb.CharAIThread, error)
	GetCharAIThread(ctx context.Context, userID, id string) (localdb.CharAIThread, error)
	CreateCharAIThread(ctx context.Context, userID string, init localdb.CharAIThread) (localdb.CharAIThread, error)
	UpdateCharAIThread(ctx context.Context, userID, id string, upd localdb.CharAIThreadUpdate) (localdb.CharAIThread, error)
	DeleteCharAIThread(ctx context.Context, userID, id string) error
	ListCharAIMessages(ctx context.Context, userID, threadID string, limit int) ([]localdb.CharAIMessage, error)
	GetCharAIMessage(ctx context.Context, userID, threadID, messageID string) (localdb.CharAIMessage, error)
	UpdateCharAIMessageContent(ctx context.Context, userID, threadID, messageID, content string) (localdb.CharAIMessage, error)
	ToggleCharAIMessagePin(ctx context.Context, userID, threadID, messageID string, pinned bool) (localdb.CharAIMessage, error)
	RewindAndEditCharAIMessage(ctx context.Context, userID, threadID, messageID, newContent string) (localdb.CharAIMessage, int, error)
	DeleteLastAssistantMessage(ctx context.Context, userID, threadID string) (bool, error)
	AppendCharAIMessage(ctx context.Context, userID, threadID, role, content, model, metaJSON string) (localdb.CharAIMessage, error)
}

// TutorStore abstracts Tutor AI threads, messages, synced config, and approved word examples.
type TutorStore interface {
	GetTutorConfig(ctx context.Context, userID string) (supabase.TutorConfigRecord, bool, error)
	SaveTutorConfig(ctx context.Context, userID string, cfg supabase.TutorConfigRecord) (supabase.TutorConfigRecord, error)
	ListTutorThreads(ctx context.Context, userID, kind string, limit int) ([]supabase.TutorThread, error)
	GetTutorThread(ctx context.Context, userID, id string) (supabase.TutorThread, error)
	CreateTutorThread(ctx context.Context, userID string, init supabase.TutorThread) (supabase.TutorThread, error)
	UpdateTutorThread(ctx context.Context, userID, id string, upd localdb.TutorThreadUpdate) (supabase.TutorThread, error)
	DeleteTutorThread(ctx context.Context, userID, id string) error
	ListTutorMessages(ctx context.Context, userID, threadID string, limit int) ([]supabase.TutorMessage, error)
	AppendTutorMessage(ctx context.Context, userID, threadID, role, lens, content, model, metaJSON string) (supabase.TutorMessage, error)
	DeleteLastTutorAssistantMessage(ctx context.Context, userID, threadID string) (bool, error)
	ListUserWordExamples(ctx context.Context, userID, targetWord string) ([]supabase.UserWordExample, error)
	SaveUserWordExample(ctx context.Context, userID string, ex supabase.UserWordExample) (supabase.UserWordExample, error)
	DeleteUserWordExample(ctx context.Context, userID, id string) error
}

// GrammarStore abstracts AI/user-created grammar lessons and per-lesson mastery progress.
type GrammarStore interface {
	ListGrammarLessons(ctx context.Context, userID string) ([]grammar.Lesson, error)
	SaveGrammarLesson(ctx context.Context, userID string, lesson grammar.Lesson) (grammar.Lesson, error)
	DeleteGrammarLesson(ctx context.Context, userID, id string) error
	ListGrammarProgress(ctx context.Context, userID string) (map[string]grammar.Progress, error)
	SaveGrammarProgress(ctx context.Context, userID, lessonID string, p grammar.Progress) error
}

// MediaStore abstracts saved translated songs/videos (Language Reactor library).
type MediaStore interface {
	ListMediaTracks(ctx context.Context, userID string) ([]media.Track, error)
	GetMediaTrack(ctx context.Context, userID, trackKey string) (media.Track, bool, error)
	SaveMediaTrack(ctx context.Context, userID string, track media.Track) (media.Track, error)
	DeleteMediaTrack(ctx context.Context, userID, trackKey string) error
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

func (s *pgStore) GetNextStudyCard(ctx context.Context, userID, mode string, engine *dictionary.Engine, skip ...string) (*supabase.StudyCard, error) {
	return supabase.GetNextStudyCard(ctx, s.pool, userID, mode, engine, skip...)
}

func (s *pgStore) SubmitCardReview(ctx context.Context, userID, cardID string, rating srs.Rating, durationMs int32, attempts ...domain.ReviewAttempt) (domain.Card, error) {
	return supabase.SubmitCardReview(ctx, s.pool, userID, cardID, rating, durationMs, attempts...)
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

func (s *pgStore) ListReaderTexts(ctx context.Context, userID string, limit int) ([]supabase.SavedReaderText, error) {
	items, err := supabase.ListLearningItems(ctx, s.pool, userID)
	if err != nil {
		return nil, err
	}
	return items.ReaderTexts(limit)
}

func (s *pgStore) GetReaderText(ctx context.Context, userID, id string) (supabase.SavedReaderText, error) {
	items, err := supabase.ListLearningItems(ctx, s.pool, userID)
	if err != nil {
		return supabase.SavedReaderText{}, err
	}
	for _, item := range items {
		if item.Kind == supabase.LearningReaderText && item.ID == id && !item.Deleted {
			return item.ReaderText()
		}
	}
	return supabase.SavedReaderText{}, domain.ErrNotFound
}

func (s *pgStore) saveLearningItem(ctx context.Context, item supabase.LearningItem) (supabase.LearningItem, error) {
	items, err := supabase.ListLearningItems(ctx, s.pool, item.UserID)
	if err != nil {
		return item, err
	}
	for _, prev := range items {
		if prev.Kind == item.Kind && prev.ID == item.ID {
			if prev.Deleted {
				return item, domain.ErrNotFound
			}
			item = item.PutAfter(prev.UpdatedAt)
			return item, supabase.ApplyLearningItem(ctx, s.pool, item)
		}
	}
	if item.Deleted {
		return item, domain.ErrNotFound
	}
	return item, supabase.ApplyLearningItem(ctx, s.pool, item)
}

func (s *pgStore) SaveReaderText(ctx context.Context, userID, id, title, content string) (supabase.SavedReaderText, error) {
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

func (s *pgStore) DeleteReaderText(ctx context.Context, userID, id string) error {
	_, err := s.saveLearningItem(ctx, supabase.NewLearningDeletion(userID, supabase.LearningReaderText, id))
	return err
}

func (s *pgStore) GetGameProgressSummary(ctx context.Context, userID string) (supabase.GameProgressSummary, error) {
	items, err := supabase.ListLearningItems(ctx, s.pool, userID)
	if err != nil {
		return supabase.GameProgressSummary{}, err
	}
	_, summary, err := items.Progress()
	return summary, err
}

func (s *pgStore) RecordGameSentenceResult(ctx context.Context, userID, key, challenge string, correct bool) (supabase.GameProgressSummary, error) {
	key = strings.TrimSpace(key)
	if userID != "" && key != "" {
		if err := supabase.RecordGameAttempt(ctx, s.pool, userID, key, challenge, correct); err != nil {
			return supabase.GameProgressSummary{}, err
		}
	}
	return s.GetGameProgressSummary(ctx, userID)
}

func (s *pgStore) ListCustomGameSentences(ctx context.Context, userID string, limit int) ([]supabase.CustomGameSentence, error) {
	items, err := supabase.ListLearningItems(ctx, s.pool, userID)
	if err != nil {
		return nil, err
	}
	return items.CustomSentences(limit)
}

func (s *pgStore) AddCustomGameSentence(ctx context.Context, userID, chineseText, pinyinText, translationPT, sourceNote string) (supabase.CustomGameSentence, error) {
	item, err := supabase.NewCustomSentenceItem(userID, chineseText, pinyinText, translationPT, sourceNote)
	if err != nil {
		return supabase.CustomGameSentence{}, err
	}
	if err := supabase.ApplyLearningItem(ctx, s.pool, item); err != nil {
		return supabase.CustomGameSentence{}, err
	}
	return item.CustomSentence()
}

func (s *pgStore) DeleteCustomGameSentence(ctx context.Context, userID, id string) error {
	_, err := s.saveLearningItem(ctx, supabase.NewLearningDeletion(userID, supabase.LearningCustomSentence, id))
	return err
}

func (s *pgStore) ListProgressiveGameCandidates(ctx context.Context, userID string, known *dictionary.UserKnownSnapshot, track string, limit int) ([]supabase.GameCandidateSentence, error) {
	items, err := supabase.ListLearningItems(ctx, s.pool, userID)
	if err != nil {
		return nil, err
	}
	custom, err := items.CustomSentences(100)
	if err != nil {
		return nil, err
	}
	progress, _, err := items.Progress()
	if err != nil {
		return nil, err
	}
	var out []supabase.GameCandidateSentence
	for _, c := range custom {
		key := "custom:" + c.ID
		out = append(out, supabase.GameCandidateSentence{
			ExampleSentence: supabase.ExampleSentence{
				ChineseText: c.ChineseText, PinyinText: c.PinyinText, TranslationPT: c.TranslationPT,
			},
			SentenceKey: key, Source: "custom", SourceNote: c.SourceNote, Progress: progress[key],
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
			ExampleSentence: ex, SentenceKey: key, Source: "tatoeba", Progress: progress[key],
		})
	}
	return out, nil
}

type postgresSyncStatusOnly struct{}

func (postgresSyncStatusOnly) Status(context.Context) localdb.SyncStatus {
	return localdb.SyncStatus{
		Mode:   "postgres",
		Online: true,
		State:  "synced",
	}
}

func (postgresSyncStatusOnly) SyncNow(context.Context) error { return nil }
func (postgresSyncStatusOnly) Trigger()                      {}
