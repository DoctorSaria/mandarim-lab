package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/gametranslator"
)

func TestCTLTimeoutForAction(t *testing.T) {
	cases := []struct {
		name     string
		action   string
		override time.Duration
		want     time.Duration
	}{
		{name: "capture_full default", action: "capture_full", want: 25 * time.Second},
		{name: "capture default", action: "capture", want: 25 * time.Second},
		{name: "select_region default", action: "select_region", want: 60 * time.Second},
		{name: "toggle_visible default", action: "toggle_visible", want: 8 * time.Second},
		{name: "custom override", action: "capture_full", override: 45 * time.Second, want: 45 * time.Second},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ctlTimeoutForAction(tc.action, tc.override); got != tc.want {
				t.Fatalf("ctlTimeoutForAction(%q, %v) = %v, want %v", tc.action, tc.override, got, tc.want)
			}
		})
	}
}

func TestFormatCTLError(t *testing.T) {
	timeoutMsg := formatCTLError("18765", "capture_full", 25*time.Second, context.DeadlineExceeded).Error()
	if !strings.Contains(timeoutMsg, "tempo esgotado (25s)") || !strings.Contains(timeoutMsg, "capture_full") {
		t.Fatalf("unexpected timeout message: %s", timeoutMsg)
	}

	connMsg := formatCTLError("18765", "capture_full", 25*time.Second, errors.New("connection refused")).Error()
	if !strings.Contains(connMsg, "HUD não encontrado em 127.0.0.1:18765") {
		t.Fatalf("unexpected connection error message: %s", connMsg)
	}
}

func TestResolveActiveProfileID(t *testing.T) {
	store, err := gametranslator.OpenProfileStore(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatalf("OpenProfileStore: %v", err)
	}
	if _, err := store.Save(gametranslator.DefaultGameProfile("endfield")); err != nil {
		t.Fatalf("Save profile: %v", err)
	}

	if got := resolveActiveProfileID("second-screen", "", []string{"/games/Endfield.exe"}, store, "default"); got != "second-screen" {
		t.Fatalf("explicit -p should win, got %q", got)
	}
	if got := resolveActiveProfileID("", "", []string{"/games/Endfield.exe"}, store, "default"); got != "endfield" {
		t.Fatalf("known binary profile should match, got %q", got)
	}
	if got := resolveActiveProfileID("", "", []string{"/games/UnknownGame.exe"}, store, "endfield"); got != "endfield" {
		t.Fatalf("configured default profile should be used when binary has no saved profile, got %q", got)
	}
}
