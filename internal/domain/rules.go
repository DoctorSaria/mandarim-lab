package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const FSRSWeightCount = 21

// defaultFSRSWeights holds the official FSRS-6 defaults, also used for new PostgreSQL settings.
var defaultFSRSWeights = [FSRSWeightCount]float64{
	0.212, 1.2931, 2.3065, 8.2956, 6.4133, 0.8334, 3.0194, 0.001,
	1.8722, 0.1666, 0.796, 1.4835, 0.0614, 0.2629, 1.6483, 0.6014,
	1.8729, 0.5425, 0.0912, 0.0658, 0.1542,
}

// ResolveFSRSWeights accepts fitted FSRS-6 parameters and falls back to its defaults
// for missing or legacy parameters. FSRS-5 weights describe a different model.
func ResolveFSRSWeights(weights []float64) [FSRSWeightCount]float64 {
	if len(weights) != FSRSWeightCount {
		return defaultFSRSWeights
	}
	// Keep the inputs in the model's parameter ranges, including a positive decay.
	bounds := [FSRSWeightCount][2]float64{
		{0.001, 100}, {0.001, 100}, {0.001, 100}, {0.001, 100},
		{1, 10}, {0.001, 4}, {0.001, 4}, {0.001, 0.75}, {0, 4.5}, {0, 0.8},
		{0.001, 3.5}, {0.001, 5}, {0.001, 0.25}, {0.001, 0.9}, {0, 4},
		{0, 1}, {1, 6}, {0, 2}, {0, 2}, {0, 0.8}, {0.1, 0.8},
	}
	for i, weight := range weights {
		if math.IsNaN(weight) || weight < bounds[i][0] || weight > bounds[i][1] {
			return defaultFSRSWeights
		}
	}
	return [FSRSWeightCount]float64(weights)
}

// DefaultUserSettings returns baseline FSRS-6 and Hanzi-First configuration for a user.
func DefaultUserSettings(userID string) UserSettings {
	return UserSettings{
		UserID:                userID,
		DailyNewHanziLimit:    10,
		DailyNewVocabLimit:    15,
		DailyReviewLimit:      200,
		EnforceHanziFirstGate: true,
		HanziUnlockMinStab:    1.0,
		DesiredRetention:      0.90,
		FSRSWeights:           slices.Clone(defaultFSRSWeights[:]),
		EnabledHanziFacets:    []CardFacet{FacetMeaning},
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
	if !(cfg.DesiredRetention > 0.70 && cfg.DesiredRetention < 0.99) {
		cfg.DesiredRetention = 0.90
	}
	if cfg.HanziUnlockMinStab < 0 {
		cfg.HanziUnlockMinStab = 0
	}
	weights := ResolveFSRSWeights(cfg.FSRSWeights)
	cfg.FSRSWeights = weights[:]
	cfg.EnabledHanziFacets = []CardFacet{FacetMeaning}
	cfg.EnabledVocabFacets = slices.DeleteFunc(slices.Clone(cfg.EnabledVocabFacets), func(f CardFacet) bool { return f == FacetWrite })
	if len(cfg.EnabledVocabFacets) == 0 {
		cfg.EnabledVocabFacets = []CardFacet{FacetMeaning, FacetAudio}
	}
	return cfg
}

// CapAudioPending counts eligible audio cards within their independent daily limits.
func CapAudioPending(cfg UserSettings, pending, pendingNew, pendingReview, newToday, reviewsToday int) int {
	newSlots := max(0, int(cfg.DailyNewVocabLimit)-newToday)
	reviewSlots := max(0, int(cfg.DailyReviewLimit)-reviewsToday)
	return pending - pendingNew - pendingReview + min(pendingNew, newSlots) + min(pendingReview, reviewSlots)
}

// SanitizeFacets keeps only valid deduplicated CardFacet string names.
func SanitizeFacets(in []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(in))
	for _, f := range in {
		f = strings.TrimSpace(f)
		switch CardFacet(f) {
		case FacetMeaning, FacetPinyin, FacetAudio, FacetSentence:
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
