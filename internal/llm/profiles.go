// Package llm provides a generic OpenAI-compatible HTTP/SSE client with strictly isolated named profiles.
// It is intentionally separate from internal/translator/.
package llm

import (
	"errors"
	"strings"
)

// ProfileName identifies an isolated LLM credential and configuration profile.
type ProfileName string

const (
	// ProfileCharAI is used exclusively by Char AI for Mandarim + Português conversation and roleplay.
	ProfileCharAI ProfileName = "char_ai"
	// ProfileTutor is reserved for future Hanzi explanation/tutoring (e.g. Ollama or another API).
	// It never falls back to ProfileCharAI and cannot read Venice credentials.
	ProfileTutor ProfileName = "tutor"
)

const (
	DefaultVeniceBaseURL  = "https://api.venice.ai/api/v1"
	DefaultVeniceModel    = "zai-org-glm-5"
	DefaultGeminiBaseURL  = "https://generativelanguage.googleapis.com"
	DefaultTutorModel     = "gemini-3.5-flash-lite"
	DefaultTutorMode      = "concise"
	DefaultTutorPinyin    = "smart"
	DefaultContextWindow  = 18
	MinContextWindow      = 4
	MaxContextWindow      = 60
	DefaultMandarinLevel  = 2
	MinMandarinLevel      = 0
	MaxMandarinLevel      = 4
)

// RecommendedTutorModels lists the default Gemini presets for the Tutor profile.
var RecommendedTutorModels = []string{
	"gemini-3.5-flash-lite",
	"gemini-3.1-flash-lite",
	"gemini-4-hydrogen",
}

var (
	// ErrUnknownProfile is returned when an unsupported profile name is requested.
	ErrUnknownProfile = errors.New("perfil LLM desconhecido")
	// ErrProfileNotConfigured is returned when the requested profile has no endpoint, model, or API key.
	ErrProfileNotConfigured = errors.New("perfil LLM não configurado")
)

// ProfileConfig stores the full runtime configuration for one named LLM profile.
// APIKey must never be logged or sent to HTML templates/client JSON.
type ProfileConfig struct {
	BaseURL                 string     `json:"base_url"`
	APIKey                  string     `json:"api_key"`
	Model                   string     `json:"model"`
	DefaultPromptMode       PromptMode `json:"default_prompt_mode,omitempty"`
	DefaultMandarinLevel    *int       `json:"default_mandarin_level,omitempty"`
	DefaultMemoryLimit      int        `json:"default_memory_limit,omitempty"`
	ResponseMode            string     `json:"response_mode,omitempty"`
	PinyinMode              string     `json:"pinyin_mode,omitempty"`
	UseSRSContext           *bool      `json:"use_srs_context,omitempty"`
	AllowExampleSuggestions *bool      `json:"allow_example_suggestions,omitempty"`
}

// MaskedProfileStatus is the safe view of a profile returned to HTML templates and JSON status APIs.
type MaskedProfileStatus struct {
	Profile                 ProfileName `json:"profile"`
	BaseURL                 string      `json:"base_url"`
	Model                   string      `json:"model"`
	DefaultPromptMode       PromptMode  `json:"default_prompt_mode"`
	DefaultMandarinLevel    int         `json:"default_mandarin_level"`
	DefaultMemoryLimit      int         `json:"default_memory_limit"`
	ResponseMode            string      `json:"response_mode,omitempty"`
	PinyinMode              string      `json:"pinyin_mode,omitempty"`
	UseSRSContext           bool        `json:"use_srs_context"`
	AllowExampleSuggestions bool        `json:"allow_example_suggestions"`
	Configured              bool        `json:"configured"`
	KeyHint                 string      `json:"key_hint,omitempty"`
}

// IsValidProfile reports whether p is a known isolated profile name.
func IsValidProfile(p ProfileName) bool {
	return p == ProfileCharAI || p == ProfileTutor
}

// DefaultCharAIConfig returns the default Venice AI configuration (without an API key).
func DefaultCharAIConfig() ProfileConfig {
	lvl := DefaultMandarinLevel
	return ProfileConfig{
		BaseURL:              DefaultVeniceBaseURL,
		Model:                DefaultVeniceModel,
		DefaultPromptMode:    PromptModePTPref,
		DefaultMandarinLevel: &lvl,
		DefaultMemoryLimit:   DefaultContextWindow,
	}
}

// DefaultTutorConfig returns the default Gemini API configuration for the Tutor profile (without an API key).
func DefaultTutorConfig() ProfileConfig {
	useSRS := true
	allowExamples := true
	return ProfileConfig{
		BaseURL:                 DefaultGeminiBaseURL,
		Model:                   DefaultTutorModel,
		DefaultMemoryLimit:      16,
		ResponseMode:            DefaultTutorMode,
		PinyinMode:              DefaultTutorPinyin,
		UseSRSContext:           &useSRS,
		AllowExampleSuggestions: &allowExamples,
	}
}

// NormalizeTutorResponseMode normalizes a tutor response mode to "concise" or "detailed".
func NormalizeTutorResponseMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "detailed") {
		return "detailed"
	}
	return DefaultTutorMode
}

// NormalizeTutorPinyinMode normalizes a tutor pinyin mode to "smart", "all", or "off".
func NormalizeTutorPinyinMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "all":
		return "all"
	case "off":
		return "off"
	default:
		return DefaultTutorPinyin
	}
}

// MaskAPIKey returns a masked representation showing only the last 4 characters.
func MaskAPIKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return ""
	}
	r := []rune(k)
	if len(r) <= 4 {
		return "••••"
	}
	return "••••" + string(r[len(r)-4:])
}

// ClampMemoryLimit normalizes a memory window limit to [MinContextWindow, MaxContextWindow].
func ClampMemoryLimit(v int) int {
	if v <= 0 {
		return DefaultContextWindow
	}
	if v < MinContextWindow {
		return MinContextWindow
	}
	if v > MaxContextWindow {
		return MaxContextWindow
	}
	return v
}

// ClampMandarinLevel normalizes a Mandarin level to [MinMandarinLevel, MaxMandarinLevel].
func ClampMandarinLevel(v int) int {
	if v < MinMandarinLevel {
		return MinMandarinLevel
	}
	if v > MaxMandarinLevel {
		return MaxMandarinLevel
	}
	return v
}

// ToMaskedStatus converts a ProfileConfig into a safe MaskedProfileStatus without exposing APIKey.
func (c ProfileConfig) ToMaskedStatus(profile ProfileName) MaskedProfileStatus {
	baseURL := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	model := strings.TrimSpace(c.Model)
	key := strings.TrimSpace(c.APIKey)
	mode := NormalizePromptMode(string(c.DefaultPromptMode))
	lvl := DefaultMandarinLevel
	if c.DefaultMandarinLevel != nil {
		lvl = ClampMandarinLevel(*c.DefaultMandarinLevel)
	} else if mode == PromptModeZHPref {
		lvl = 4
	}
	if lvl == 4 {
		mode = PromptModeZHPref
	} else {
		mode = PromptModePTPref
	}
	memLimit := ClampMemoryLimit(c.DefaultMemoryLimit)
	respMode := ""
	pinyinMode := ""
	useSRS := false
	allowExamples := false
	if profile == ProfileTutor {
		respMode = NormalizeTutorResponseMode(c.ResponseMode)
		pinyinMode = NormalizeTutorPinyinMode(c.PinyinMode)
		useSRS = true
		if c.UseSRSContext != nil {
			useSRS = *c.UseSRSContext
		}
		allowExamples = true
		if c.AllowExampleSuggestions != nil {
			allowExamples = *c.AllowExampleSuggestions
		}
	}
	return MaskedProfileStatus{
		Profile:                 profile,
		BaseURL:                 baseURL,
		Model:                   model,
		DefaultPromptMode:       mode,
		DefaultMandarinLevel:    lvl,
		DefaultMemoryLimit:      memLimit,
		ResponseMode:            respMode,
		PinyinMode:              pinyinMode,
		UseSRSContext:           useSRS,
		AllowExampleSuggestions: allowExamples,
		Configured:              key != "" && baseURL != "" && model != "",
		KeyHint:                 MaskAPIKey(key),
	}
}

func defaultProfileConfig(profile ProfileName) ProfileConfig {
	if profile == ProfileCharAI {
		return DefaultCharAIConfig()
	}
	if profile == ProfileTutor {
		return DefaultTutorConfig()
	}
	lvl := DefaultMandarinLevel
	return ProfileConfig{
		DefaultPromptMode:    PromptModePTPref,
		DefaultMandarinLevel: &lvl,
		DefaultMemoryLimit:   DefaultContextWindow,
	}
}
