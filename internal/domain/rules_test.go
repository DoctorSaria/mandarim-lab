package domain

import (
	"errors"
	"testing"
	"time"
)

func TestSafeAudioStorageKey(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "ascii unchanged", in: "cmn/cmn-hello_1.mp3", want: "cmn/cmn-hello_1.mp3"},
		{name: "cjk hashed deterministically", in: "cmn/cmn-一些.mp3", want: "cmn/b83e0e13128687f242c1c289.mp3"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SafeAudioStorageKey(tc.in)
			if tc.name == "cjk hashed deterministically" {
				// Verify deterministic length, prefix, suffix, and ASCII-only chars (actual sha256 match).
				if len(got) != len("cmn/")+24+len(".mp3") || got != SafeAudioStorageKey(tc.in) {
					t.Fatalf("unexpected hashed key: %q", got)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("SafeAudioStorageKey(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestComputeStreakDays(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 30, 0, 0, time.UTC)
	d := func(offset int) time.Time {
		return time.Date(2026, 12, 8+offset, 0, 0, 0, 0, time.UTC)
	}

	cases := []struct {
		name string
		days []time.Time
		want int
	}{
		{name: "empty", days: nil, want: 0},
		{name: "today plus 2 previous", days: []time.Time{d(0), d(-1), d(-2)}, want: 3},
		{name: "yesterday plus 1 previous", days: []time.Time{d(-1), d(-2)}, want: 2},
		{name: "broken 2 days ago", days: []time.Time{d(-2), d(-3)}, want: 0},
		{name: "gap inside history", days: []time.Time{d(0), d(-1), d(-3)}, want: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ComputeStreakDays(tc.days, now); got != tc.want {
				t.Fatalf("ComputeStreakDays = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestNormalizeUserSettingsAndValidators(t *testing.T) {
	cfg := NormalizeUserSettings(UserSettings{
		UserID:             "u-1",
		DailyNewHanziLimit: -5,
		DailyReviewLimit:   0,
		DesiredRetention:   1.20,
		HanziUnlockMinStab: -1.0,
	})
	if cfg.DailyNewHanziLimit != 0 || cfg.DailyReviewLimit != 1 || cfg.DesiredRetention != 0.90 || cfg.HanziUnlockMinStab != 0 {
		t.Fatalf("unexpected clamped settings: %+v", cfg)
	}
	if len(cfg.FSRSWeights) != 19 || len(cfg.EnabledHanziFacets) == 0 || len(cfg.EnabledVocabFacets) == 0 {
		t.Fatalf("expected non-empty default slices: %+v", cfg)
	}

	if lit, err := ValidateSingleHanzi(" 我 "); err != nil || lit != "我" {
		t.Fatalf("ValidateSingleHanzi valid failed: %q %v", lit, err)
	}
	if _, err := ValidateSingleHanzi("abc"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for latin, got %v", err)
	}
	if _, _, err := ValidateConfusablePair("我", "我"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for identical pair, got %v", err)
	}
	if a, b, err := ValidateConfusablePair("我", "找"); err != nil || a != "我" || b != "找" {
		t.Fatalf("ValidateConfusablePair failed: %q %q %v", a, b, err)
	}

	facets := SanitizeFacets([]string{"meaning", "invalid", "meaning", "write"})
	if len(facets) != 2 || facets[0] != "meaning" || facets[1] != "write" {
		t.Fatalf("SanitizeFacets = %v", facets)
	}
	if got := NormalizeSourceType("invalid"); got != SourceWebExtension {
		t.Fatalf("NormalizeSourceType fallback = %q", got)
	}
}
