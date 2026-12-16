package supabase

import "time"

// GameProgressSummary tracks the user's progressive sentence journey XP, level, and mastery counts.
type GameProgressSummary struct {
	Level         int `json:"level"`
	TotalXP       int `json:"total_xp"`
	LevelXP       int `json:"level_xp"`
	NextLevelXP   int `json:"next_level_xp"`
	MasteredCount int `json:"mastered_count"`
	SeenCount     int `json:"seen_count"`
	CustomCount   int `json:"custom_count"`
}

// SentenceProgressRecord holds local mastery and cooldown state for one sentence key.
type SentenceProgressRecord struct {
	SentenceKey string    `json:"sentence_key"`
	SeenCount   int       `json:"seen_count"`
	PassCount   int       `json:"pass_count"`
	FailCount   int       `json:"fail_count"`
	MasteryTier int       `json:"mastery_tier"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// CustomGameSentence represents a real-world/internet sentence saved by the user for active games.
type CustomGameSentence struct {
	ID            string    `json:"id"`
	ChineseText   string    `json:"chinese_text"`
	PinyinText    string    `json:"pinyin_text"`
	TranslationPT string    `json:"translation_pt"`
	SourceNote    string    `json:"source_note"`
	CreatedAt     time.Time `json:"created_at"`
}

// GameCandidateSentence unifies Tatoeba, custom, and mined sentences with local progress metadata.
type GameCandidateSentence struct {
	ExampleSentence
	SentenceKey string
	Source      string // "tatoeba", "custom", "mined"
	SourceNote  string
	HanziChars  []string
	CharLen     int
	Progress    SentenceProgressRecord
}
