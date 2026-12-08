// Package gametranslator implements the offline-first Linux game subtitle overlay engine,
// screen region capture + frame-diff gate, OCR client, and per-game profile persistence.
package gametranslator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/rubuska/mandarim-lab/internal/translator"
)

// OverlayMode controls whether the HUD floats above, covers the subtitle box, or renders in-place (AR).
const (
	OverlayModeAbove   = "above"
	OverlayModeCover   = "cover"
	OverlayModeInPlace = "inplace"
)

// Region defines a screen rectangle in compositor coordinates.
type Region struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// IsValid reports whether the region has strictly positive width and height.
func (r Region) IsValid() bool {
	return r.W > 0 && r.H > 0
}

// GrimGeometry formats the region as expected by grim (`-g "x,y wxh"`).
func (r Region) GrimGeometry() string {
	return fmt.Sprintf("%d,%d %dx%d", r.X, r.Y, r.W, r.H)
}

// ParseRegion parses `"x,y,w,h"`, `"x,y wxh"`, or `"x y w h"` geometry strings.
func ParseRegion(raw string) (Region, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Region{}, nil
	}
	norm := strings.NewReplacer(",", " ", "x", " ", "X", " ").Replace(s)
	fields := strings.Fields(norm)
	if len(fields) != 4 {
		return Region{}, fmt.Errorf("região inválida %q (use x,y,w,h ou 'x,y wxh')", raw)
	}
	vals := make([]int, 4)
	for i, f := range fields {
		v, err := strconv.Atoi(f)
		if err != nil {
			return Region{}, fmt.Errorf("coordenada inválida em %q: %w", raw, err)
		}
		vals[i] = v
	}
	reg := Region{X: vals[0], Y: vals[1], W: vals[2], H: vals[3]}
	if !reg.IsValid() {
		return Region{}, fmt.Errorf("largura e altura da região devem ser > 0 (%+v)", reg)
	}
	return reg, nil
}

// GameProfile stores per-game overlay, capture, colorization, and translation settings.
type GameProfile struct {
	GameID             string `json:"game_id"`
	Region             Region `json:"region"`
	OverlayMode        string `json:"overlay_mode"`         // "above" | "cover"
	XRayMode           string `json:"xray_mode"`            // "grammar" | "srs" | "off"
	AutoCapture        bool   `json:"auto_capture"`         // hybrid frame-diff OCR watcher
	CoverAutoCapture   bool   `json:"cover_auto_capture"`   // disabled by default so cover box never OCRs itself
	PollIntervalMs     int    `json:"poll_interval_ms"`     // default 450ms
	StabilizeMs        int    `json:"stabilize_ms"`         // default 180ms
	FromLang           string `json:"from_lang"`            // default "zh"
	ToLang             string `json:"to_lang"`              // default "en"
	TranslatorProvider string `json:"translator_provider"`  // "local_ct2" | "cloud_api" | "off"
	ModelProfile       string `json:"model_profile"`        // "opus-mt-zh-en" | "nllb-600m"
	ShowPinyin         bool   `json:"show_pinyin"`          // inline pinyin above subtitle tokens
	ShowZhuyin         bool   `json:"show_zhuyin"`          // optional zhuyin in popup
	NoOverlay          bool   `json:"no_overlay"`           // optional per-profile headless mode (e.g. second monitor /control)
	EnableEvdev        *bool  `json:"enable_evdev,omitempty"`    // optional per-profile evdev override
	WatchClipboard     *bool  `json:"watch_clipboard,omitempty"` // optional per-profile clipboard override
}

// DefaultGameProfile constructs a clean English-first, Wayland-safe default profile.
func DefaultGameProfile(gameID string) GameProfile {
	id := strings.TrimSpace(gameID)
	if id == "" {
		id = "default"
	}
	return GameProfile{
		GameID:             id,
		OverlayMode:        OverlayModeAbove,
		XRayMode:           "grammar",
		AutoCapture:        true,
		CoverAutoCapture:   false,
		PollIntervalMs:     450,
		StabilizeMs:        180,
		FromLang:           "zh",
		ToLang:             "en",
		TranslatorProvider: translator.ProviderLocalCT2,
		ModelProfile:       "opus-mt-zh-en",
		ShowPinyin:         true,
		ShowZhuyin:         false,
	}
}

// PresetProfile returns an opinionated game profile preset ("minecraft", "safe-online").
func PresetProfile(name string) (GameProfile, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	switch key {
	case "minecraft":
		evdevTrue := true
		clipTrue := true
		p := DefaultGameProfile("minecraft")
		p.OverlayMode = OverlayModeInPlace
		p.XRayMode = "grammar"
		p.AutoCapture = true
		p.PollIntervalMs = 400
		p.StabilizeMs = 150
		p.FromLang = "zh"
		p.ToLang = "en"
		p.TranslatorProvider = translator.ProviderLocalCT2
		p.ShowPinyin = true
		p.EnableEvdev = &evdevTrue
		p.WatchClipboard = &clipTrue
		return p.Normalize(), true
	case "safe-online", "online":
		evdevFalse := false
		clipTrue := true
		p := DefaultGameProfile("safe-online")
		p.OverlayMode = OverlayModeAbove
		p.XRayMode = "grammar"
		p.AutoCapture = false
		p.FromLang = "zh"
		p.ToLang = "en"
		p.TranslatorProvider = translator.ProviderLocalCT2
		p.ShowPinyin = true
		p.EnableEvdev = &evdevFalse
		p.WatchClipboard = &clipTrue
		return p.Normalize(), true
	default:
		return GameProfile{}, false
	}
}

// Normalize clamps fields to valid defaults while preserving GameID and Region.
func (p GameProfile) Normalize() GameProfile {
	if strings.TrimSpace(p.GameID) == "" {
		p.GameID = "default"
	}
	switch p.OverlayMode {
	case OverlayModeAbove, OverlayModeCover, OverlayModeInPlace:
	default:
		p.OverlayMode = OverlayModeAbove
	}
	switch p.XRayMode {
	case "grammar", "srs", "off":
	default:
		p.XRayMode = "grammar"
	}
	if p.PollIntervalMs < 200 || p.PollIntervalMs > 5000 {
		p.PollIntervalMs = 450
	}
	if p.StabilizeMs < 0 || p.StabilizeMs > 2000 {
		p.StabilizeMs = 180
	}
	p.FromLang = translator.NormalizeLang(p.FromLang, "zh")
	p.ToLang = translator.NormalizeLang(p.ToLang, "en")
	if prov := translator.NormalizeProvider(p.TranslatorProvider); prov != "" {
		p.TranslatorProvider = prov
	} else {
		p.TranslatorProvider = translator.ProviderLocalCT2
	}
	if strings.TrimSpace(p.ModelProfile) == "" {
		if (p.FromLang == "zh" && p.ToLang == "pt") || p.FromLang == "pt" || p.ToLang == "zh" {
			p.ModelProfile = "nllb-600m"
		} else {
			p.ModelProfile = "opus-mt-zh-en"
		}
	}
	return p
}

// ProfileStore persists per-game profiles cleanly to a local JSON file.
type ProfileStore struct {
	mu       sync.Mutex
	path     string
	profiles map[string]GameProfile
}

// OpenProfileStore loads (or initializes) a local JSON profile store.
func OpenProfileStore(path string) (*ProfileStore, error) {
	if strings.TrimSpace(path) == "" {
		path = filepath.Join("data/local", "game_profiles.json")
	}
	ps := &ProfileStore{
		path:     path,
		profiles: make(map[string]GameProfile),
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ps, nil
	}
	if err != nil {
		return nil, fmt.Errorf("falha ao ler perfis %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &ps.profiles); err != nil {
			return nil, fmt.Errorf("falha ao parsear perfis %s: %w", path, err)
		}
	}
	return ps, nil
}

// Get returns the normalized profile for gameID (creating defaults in memory if unseen).
func (s *ProfileStore) Get(gameID string) GameProfile {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := strings.TrimSpace(gameID)
	if id == "" {
		id = "default"
	}
	if p, ok := s.profiles[id]; ok {
		p.GameID = id
		return p.Normalize()
	}
	return DefaultGameProfile(id)
}

// Has reports whether a saved profile exists for gameID.
func (s *ProfileStore) Has(gameID string) bool {
	if s == nil {
		return false
	}
	id := strings.TrimSpace(gameID)
	if id == "" {
		id = "default"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.profiles[id]
	return ok
}

// Save stores profile p atomically on disk.
func (s *ProfileStore) Save(p GameProfile) (GameProfile, error) {
	p = p.Normalize()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profiles[p.GameID] = p
	if err := s.writeLocked(); err != nil {
		return p, err
	}
	return p, nil
}

// Delete removes a named profile (cannot remove "default").
func (s *ProfileStore) Delete(gameID string) error {
	id := strings.TrimSpace(gameID)
	if id == "" || id == "default" {
		return fmt.Errorf("não é possível remover o perfil base %q", "default")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.profiles[id]; !ok {
		return nil
	}
	delete(s.profiles, id)
	return s.writeLocked()
}

func (s *ProfileStore) writeLocked() error {
	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("falha ao criar diretório %s: %w", dir, err)
		}
	}
	data, err := json.MarshalIndent(s.profiles, "", "  ")
	if err != nil {
		return fmt.Errorf("falha ao serializar perfis: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("falha ao gravar %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("falha ao mover %s -> %s: %w", tmp, s.path, err)
	}
	return nil
}

// List returns all saved game profiles ordered by GameID.
func (s *ProfileStore) List() []GameProfile {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]GameProfile, 0, len(s.profiles))
	for _, p := range s.profiles {
		out = append(out, p.Normalize())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].GameID < out[j].GameID
	})
	return out
}
