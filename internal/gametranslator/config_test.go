package gametranslator

import (
	"path/filepath"
	"testing"
)

func TestParseKeyComboAndActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      string
		want    KeyCombo
		wantErr bool
	}{
		{
			name: "alt_shift_c",
			in:   "alt + shift + c",
			want: KeyCombo{Alt: true, Shift: true, KeyCode: 46, KeyName: "C"},
		},
		{
			name: "ctrl_left",
			in:   "Ctrl+Left",
			want: KeyCombo{Ctrl: true, KeyCode: 105, KeyName: "Left"},
		},
		{
			name: "super_f10",
			in:   "Super+F10",
			want: KeyCombo{Super: true, KeyCode: 68, KeyName: "F10"},
		},
		{
			name: "left_bracket_single_key",
			in:   "[",
			want: KeyCombo{KeyCode: 26, KeyName: "["},
		},
		{
			name: "right_bracket_single_key",
			in:   "]",
			want: KeyCombo{KeyCode: 27, KeyName: "]"},
		},
		{
			name:    "empty_error",
			in:      "   ",
			wantErr: true,
		},
		{
			name:    "no_main_key_error",
			in:      "Alt+Shift",
			wantErr: true,
		},
		{
			name:    "unsupported_key_error",
			in:      "Alt+Banana",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseKeyCombo(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseKeyCombo(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}

	if got := NormalizeAction("next-word"); got != "next_word" {
		t.Fatalf("NormalizeAction(next-word) = %q, want next_word", got)
	}
	if got := NormalizeAction("capture-full"); got != "capture_full" {
		t.Fatalf("NormalizeAction(capture-full) = %q, want capture_full", got)
	}
	if got := NormalizeAction("quit"); got != "quit" {
		t.Fatalf("NormalizeAction(quit) = %q, want quit", got)
	}
	if specs := OrderedActionSpecs(); len(specs) < 17 {
		t.Fatalf("expected at least 17 action specs, got %d", len(specs))
	}
}

func TestConfigStoreSaveAndReload(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "hud_cfg.json")
	cs, err := OpenConfigStore(path)
	if err != nil {
		t.Fatalf("OpenConfigStore: %v", err)
	}
	def := cs.Get()
	if !def.ClickThroughDefault || def.ShowToolbar || def.BlurPx != 14 || def.EnableEvdevHotkeys || def.DefaultProfile != "default" {
		t.Fatalf("unexpected default HUDConfig: %+v", def)
	}
	if def.Hotkeys["capture_full"] != "[" || def.Hotkeys["capture"] != "]" || def.Hotkeys["toggle_visible"] != "Alt+Shift+C" {
		t.Fatalf("unexpected default hotkeys: %+v", def.Hotkeys)
	}

	def.BlurPx = 99 // clamped to 32
	def.BgOpacity = 0.25
	def.DefaultProfile = "endfield"
	def.WatchClipboard = true
	def.Hotkeys["capture"] = "ctrl+alt+p"
	saved, err := cs.Save(def)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if saved.BlurPx != 32 || saved.DefaultProfile != "endfield" || saved.Hotkeys["capture"] != "Ctrl+Alt+P" {
		t.Fatalf("unexpected saved HUDConfig: %+v", saved)
	}

	reloadedStore, err := OpenConfigStore(path)
	if err != nil {
		t.Fatalf("reload OpenConfigStore: %v", err)
	}
	reloaded := reloadedStore.Get()
	if reloaded.BlurPx != 32 || reloaded.DefaultProfile != "endfield" || !reloaded.WatchClipboard || reloaded.Hotkeys["capture"] != "Ctrl+Alt+P" {
		t.Fatalf("unexpected reloaded HUDConfig: %+v", reloaded)
	}
}
