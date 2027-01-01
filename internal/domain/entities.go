package domain

import (
	"encoding/json"
	"errors"
	"time"
)

// Domain sentinel errors translated at transport boundaries.
var (
	ErrNotFound       = errors.New("recurso não encontrado")
	ErrUnauthorized   = errors.New("não autorizado")
	ErrInvalidInput   = errors.New("entrada inválida")
	ErrReviewConflict = errors.New("o card mudou desde que foi exibido")
)

// CardSubjectType identifies whether a study card targets a single Hanzi or a vocabulary word.
type CardSubjectType string

const (
	CardSubjectHanzi CardSubjectType = "hanzi"
	CardSubjectVocab CardSubjectType = "vocab"
)

// CardFacet identifies the study dimension of a card.
type CardFacet string

const (
	FacetMeaning  CardFacet = "meaning"
	FacetPinyin   CardFacet = "pinyin"
	FacetAudio    CardFacet = "audio"
	FacetWrite    CardFacet = "write"
	FacetSentence CardFacet = "sentence"
)

// FSRSState represents the scheduling state of a card.
type FSRSState string

const (
	FSRSStateNew        FSRSState = "new"
	FSRSStateLearning   FSRSState = "learning"
	FSRSStateReview     FSRSState = "review"
	FSRSStateRelearning FSRSState = "relearning"
)

// MiningSourceType identifies how a sentence or card was added.
type MiningSourceType string

const (
	SourceAnkiImport   MiningSourceType = "anki_import"
	SourceWebExtension MiningSourceType = "web_extension"
	SourceGameOCR      MiningSourceType = "game_ocr"
	SourceManual       MiningSourceType = "manual"
)

// Etymology holds Make Me a Hanzi character etymology metadata.
type Etymology struct {
	Type     string `json:"type,omitempty"`
	Phonetic string `json:"phonetic,omitempty"`
	Semantic string `json:"semantic,omitempty"`
	Hint     string `json:"hint,omitempty"`
}

// StrokesSVG holds SVG stroke paths and median points from Make Me a Hanzi.
type StrokesSVG struct {
	Strokes []string    `json:"strokes"`
	Medians [][][]int16 `json:"medians"`
}

// Hanzi represents Layer 1 (atomic Chinese character) in the Hanzi-First domain model.
type Hanzi struct {
	Literal          string
	Traditional      string
	PinyinReadings   []string
	ZhuyinReadings   []string
	MeaningsEN       []string
	MeaningsPT       []string
	PoSTags          []string
	Radical          string
	StrokeCount      int16
	Decomposition    string
	Etymology        json.RawMessage
	StrokesSVG       json.RawMessage
	AudioStorageKey  string
	HSKLevelMin      int16
	FrequencyRank    int32
	IsStandaloneWord bool
}

// VocabItem represents Layer 2 & 3 (curated vocabulary word + PoS tags).
type VocabItem struct {
	ID                string
	Simplified        string
	Traditional       string
	Pinyin            string
	PinyinNumbered    string
	Zhuyin            string
	PoSTags           []string
	MeaningsEN        []string
	MeaningsPT        []string
	MeaningRawHTML    string
	HSKLevelMin       int16
	HSKLevels         []int16
	AudioStorageKey   string
	AudioOriginalName string
	AnkiGUID          string
}

// HSKSyllabusEntry preserves each official New HSK 3.0 syllabus occurrence from the .apkg.
type HSKSyllabusEntry struct {
	VocabID     string
	Simplified  string
	Traditional string
	Pinyin      string
	HSKLevel    int16
	HSKLabel    string
	PoSRaw      string
	DeckOrder   int32
	AnkiNoteID  int64
}

// CedictEntry represents an entry from the CC-CEDICT dictionary.
type CedictEntry struct {
	ID             int64
	Simplified     string
	Traditional    string
	PinyinNumbered string
	PinyinMarks    string
	PoSTags        []string
	Definitions    []string
	Classifiers    []string
	VariantOf      string
	Registers      []string
	NotePT         string
	RefStandard    string
	RawLine        string
}

// Sentence represents a mined example sentence for contextual study.
type Sentence struct {
	ID              string
	UserID          string
	TargetHanzi     string
	TargetVocabID   string
	ChineseText     string
	TargetWordText  string
	TargetPoS       string
	PinyinText      string
	TranslationText string
	AudioStorageKey string
	ScreenshotKey   string
	SourceType      MiningSourceType
	SourceTitle     string
	SourceURL       string
	CreatedAt       time.Time
}

// Card represents a polymorphic FSRS card targeting either a Hanzi or a VocabItem.
type Card struct {
	ID            string
	UserID        string
	SubjectType   CardSubjectType
	HanziLiteral  string
	VocabID       string
	SentenceID    string
	Facet         CardFacet
	State         FSRSState
	DueAt         time.Time
	Stability     float64
	Difficulty    float64
	ElapsedDays   int32
	ScheduledDays int32
	Reps          int32
	Lapses        int32
	LearningStep  int16
	LastReviewAt  *time.Time
	IsSuspended   bool
	IsBuried      bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ReviewLog represents an immutable FSRS review event.
type ReviewLog struct {
	ID               string
	CardID           string
	UserID           string
	Rating           int16
	StateBefore      FSRSState
	StabilityBefore  float64
	DifficultyBefore float64
	ElapsedDays      int32
	ScheduledDays    int32
	ReviewDurationMs int32
	ReviewedAt       time.Time
}

// ReviewAttempt makes confirmation of a provisional review safe to retry.
type ReviewAttempt struct {
	ID      string
	Version time.Time
}

// UserSettings stores per-user FSRS parameters and Hanzi-First gating configuration.
type UserSettings struct {
	UserID                string
	DailyNewHanziLimit    int16
	DailyNewVocabLimit    int16
	DailyReviewLimit      int16
	EnforceHanziFirstGate bool
	HanziUnlockMinStab    float64
	DesiredRetention      float64
	FSRSWeights           []float64
	EnabledHanziFacets    []CardFacet
	EnabledVocabFacets    []CardFacet
	ShowTraditional       bool
	ShowZhuyin            bool
}
