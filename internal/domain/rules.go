package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultFSRSWeights holds the official FSRS-5 19 default parameters matching 0001_initial_schema.sql.
var DefaultFSRSWeights = [19]float64{
	0.40255, 1.18385, 3.173, 15.69105, 7.1949, 0.5345, 1.4604, 0.0046,
	1.54575, 0.1192, 1.01925, 1.9395, 0.11, 0.29605, 2.2698, 0.2315,
	2.9898, 0.51655, 0.6621,
}

// DefaultUserSettings returns baseline FSRS-5 and Hanzi-First configuration for a user.
func DefaultUserSettings(userID string) UserSettings {
	return UserSettings{
		UserID:                userID,
		DailyNewHanziLimit:    10,
		DailyNewVocabLimit:    15,
		DailyReviewLimit:      200,
		EnforceHanziFirstGate: true,
		HanziUnlockMinStab:    1.0,
		DesiredRetention:      0.90,
		FSRSWeights:           append([]float64(nil), DefaultFSRSWeights[:]...),
		EnabledHanziFacets:    []CardFacet{FacetMeaning, FacetWrite},
		EnabledVocabFacets:    []CardFacet{FacetMeaning, FacetAudio},
		ShowTraditional:       true,
		ShowZhuyin:            false,
	}
}

// NormalizeUserSettings clamps numerical FSRS settings and applies safe defaults for missing slices.
func NormalizeUserSettings(cfg UserSettings) UserSettings {
	if cfg.DailyNewHanziLimit < 0 {
		cfg.DailyNewHanziLimit = 0
	}
	if cfg.DailyNewVocabLimit < 0 {
		cfg.DailyNewVocabLimit = 0
	}
	if cfg.DailyReviewLimit < 1 {
		cfg.DailyReviewLimit = 1
	}
	if cfg.DesiredRetention <= 0.70 || cfg.DesiredRetention >= 0.99 {
		cfg.DesiredRetention = 0.90
	}
	if cfg.HanziUnlockMinStab < 0 {
		cfg.HanziUnlockMinStab = 0
	}
	if len(cfg.FSRSWeights) != 19 {
		cfg.FSRSWeights = append([]float64(nil), DefaultFSRSWeights[:]...)
	}
	if len(cfg.EnabledHanziFacets) == 0 {
		cfg.EnabledHanziFacets = []CardFacet{FacetMeaning, FacetWrite}
	}
	if len(cfg.EnabledVocabFacets) == 0 {
		cfg.EnabledVocabFacets = []CardFacet{FacetMeaning, FacetAudio}
	}
	return cfg
}

// SanitizeFacets keeps only valid deduplicated CardFacet string names.
func SanitizeFacets(in []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(in))
	for _, f := range in {
		f = strings.TrimSpace(f)
		switch CardFacet(f) {
		case FacetMeaning, FacetPinyin, FacetAudio, FacetWrite, FacetSentence:
			if _, ok := seen[f]; !ok {
				seen[f] = struct{}{}
				out = append(out, f)
			}
		}
	}
	return out
}

// FacetsToStrings converts typed CardFacet slices into string slices with a safe fallback.
func FacetsToStrings(in []CardFacet, fallback []string) []string {
	if len(in) == 0 {
		return append([]string(nil), fallback...)
	}
	out := make([]string, 0, len(in))
	for _, f := range in {
		out = append(out, string(f))
	}
	return out
}

// NormalizeSourceType validates a mining source type string, defaulting to web_extension.
func NormalizeSourceType(raw string) MiningSourceType {
	switch MiningSourceType(strings.TrimSpace(raw)) {
	case SourceAnkiImport, SourceWebExtension, SourceGameOCR, SourceManual:
		return MiningSourceType(strings.TrimSpace(raw))
	default:
		return SourceWebExtension
	}
}

// ValidateSingleHanzi trims raw and ensures it is a single valid CJK ideograph.
func ValidateSingleHanzi(raw string) (string, error) {
	lit := strings.TrimSpace(raw)
	if utf8.RuneCountInString(lit) != 1 {
		return "", fmt.Errorf("%w: caractere deve conter exatamente 1 runa", ErrInvalidInput)
	}
	r, _ := utf8.DecodeRuneInString(lit)
	if !IsHanzi(r) {
		return "", fmt.Errorf("%w: %q não é um Hanzi CJK válido", ErrInvalidInput, lit)
	}
	return lit, nil
}

// ValidateConfusablePair validates two distinct single-character Hanzi for bidirectional confusion alerts.
func ValidateConfusablePair(aRaw, bRaw string) (string, string, error) {
	a, err := ValidateSingleHanzi(aRaw)
	if err != nil {
		return "", "", fmt.Errorf("%w: caractere base inválido", err)
	}
	b, err := ValidateSingleHanzi(bRaw)
	if err != nil {
		return "", "", fmt.Errorf("%w: informe um caractere Hanzi válido para comparar", ErrInvalidInput)
	}
	if a == b {
		return "", "", fmt.Errorf("%w: informe um caractere Hanzi distinto para comparar", ErrInvalidInput)
	}
	return a, b, nil
}

// ComputeStreakDays counts consecutive active UTC days ending today or yesterday
// from a descending list of UTC study dates.
func ComputeStreakDays(sortedDescUTCDays []time.Time, now time.Time) int {
	today := now.UTC().Truncate(24 * time.Hour)
	streak := 0
	expected := today
	first := true

	for _, rawDay := range sortedDescUTCDays {
		day := rawDay.UTC().Truncate(24 * time.Hour)
		if first {
			first = false
			if day.Equal(today) {
				streak = 1
				expected = today.AddDate(0, 0, -1)
				continue
			}
			if day.Equal(today.AddDate(0, 0, -1)) {
				streak = 1
				expected = today.AddDate(0, 0, -2)
				continue
			}
			return 0
		}
		if day.Equal(expected) {
			streak++
			expected = expected.AddDate(0, 0, -1)
		} else if day.Before(expected) {
			break
		}
	}
	return streak
}

// SafeAudioStorageKey maps any non-ASCII/CJK storage key into a deterministic S3-safe ASCII key
// ("cmn/<sha256_24>.mp3"), matching public.safe_audio_storage_key(TEXT) in PostgreSQL.
func SafeAudioStorageKey(key string) string {
	if key == "" {
		return ""
	}
	asciiSafe := true
	for i := 0; i < len(key); i++ {
		c := key[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '/' || c == '.' || c == '_' || c == '-') {
			asciiSafe = false
			break
		}
	}
	if asciiSafe {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "cmn/" + hex.EncodeToString(sum[:])[:24] + ".mp3"
}
