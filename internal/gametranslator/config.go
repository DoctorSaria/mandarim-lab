package gametranslator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// ActionSpec describes one user-controllable HUD command shared across evdev hotkeys, `ctl`, `/control`, and `/game-hud`.
type ActionSpec struct {
	Action      string `json:"action"`
	CTLCommand  string `json:"ctl_command"`
	LabelPT     string `json:"label_pt"`
	Description string `json:"description"`
}

// OrderedActionSpecs returns the canonical ordered list of HUD commands.
func OrderedActionSpecs() []ActionSpec {
	return []ActionSpec{
		{Action: "capture_full", CTLCommand: "capture-full", LabelPT: "Capturar Tela Toda", Description: "Captura a tela inteira com grim + OCR (sem precisar selecionar região)."},
		{Action: "capture", CTLCommand: "capture", LabelPT: "Capturar Região Marcada", Description: "Dispara captura OCR manual imediata na área selecionada."},
		{Action: "toggle_visible", CTLCommand: "toggle-visible", LabelPT: "Ativar / Desativar HUD", Description: "Liga ou desliga o overlay e pausa o Auto-OCR enquanto desativado."},
		{Action: "toggle_auto", CTLCommand: "toggle-auto", LabelPT: "Alternar Auto-OCR", Description: "Liga ou pausa a detecção automática por mudança de quadro."},
		{Action: "toggle_mode", CTLCommand: "toggle-mode", LabelPT: "Alternar Cobrir / Acima", Description: "Alterna entre cobrir a legenda original ou flutuar acima."},
		{Action: "toggle_xray", CTLCommand: "toggle-xray", LabelPT: "Alternar Cores Raio-X", Description: "Cicla entre Gramática, Meu Banco SRS e Sem Cores."},
		{Action: "toggle_interactive", CTLCommand: "toggle-interactive", LabelPT: "Alternar Passivo / Clicável", Description: "Alterna entre overlay puramente visual (click-through) e modo clicável."},
		{Action: "prev_word", CTLCommand: "prev-word", LabelPT: "Palavra Anterior", Description: "Seleciona a palavra chinesa anterior e abre o popup 3 camadas."},
		{Action: "next_word", CTLCommand: "next-word", LabelPT: "Próxima Palavra", Description: "Seleciona a próxima palavra chinesa e abre o popup 3 camadas."},
		{Action: "prev_line", CTLCommand: "prev-line", LabelPT: "Legenda Anterior (Histórico)", Description: "Volta para a legenda anterior do histórico da sessão."},
		{Action: "next_line", CTLCommand: "next-line", LabelPT: "Próxima Legenda (Histórico)", Description: "Avança para a legenda seguinte no histórico da sessão."},
		{Action: "mine_word", CTLCommand: "mine-word", LabelPT: "Minerar Palavra + Frase", Description: "Salva a palavra selecionada (ou 1ª da frase) no SQLite offline."},
		{Action: "mine_hanzi", CTLCommand: "mine-hanzi", LabelPT: "Minerar Hanzi", Description: "Salva o Hanzi selecionado no SQLite offline (source=game_ocr)."},
		{Action: "play_audio", CTLCommand: "play-audio", LabelPT: "Ouvir Áudio Local", Description: "Reproduz o .mp3 local ou TTS da palavra/Hanzi selecionado."},
		{Action: "cycle_lang", CTLCommand: "cycle-lang", LabelPT: "Trocar Idioma Tradução", Description: "Alterna a tradução entre ZH→EN, ZH→PT e Desligado."},
		{Action: "select_region", CTLCommand: "select-region", LabelPT: "Selecionar Região (slurp)", Description: "Abre o seletor retangular para marcar a área da legenda."},
		{Action: "clear", CTLCommand: "clear", LabelPT: "Limpar Caixas da Tela", Description: "Remove as caixas/legendas atuais da tela do HUD."},
		{Action: "quit", CTLCommand: "quit", LabelPT: "Encerrar HUD", Description: "Fecha completamente o mandarim-hud, o overlay e o sidecar."},
	}
}

// NormalizeAction maps CLI hyphenated aliases (`next-word`) to canonical action names (`next_word`).
func NormalizeAction(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", "_")
	if s == "clear_overlay" {
		return "clear"
	}
	switch s {
	case "capture", "capture_full", "toggle_auto", "toggle_mode", "toggle_xray",
		"toggle_interactive", "toggle_visible", "prev_word", "next_word",
		"clear_selection", "clear", "prev_line", "next_line", "mine_word",
		"mine_hanzi", "play_audio", "cycle_lang", "select_region", "quit":
		return s
	default:
		return ""
	}
}

// HUDConfig stores shared global HUD behavior, frameless blur aesthetics, default profile, and default hotkeys.
type HUDConfig struct {
	DefaultProfile      string            `json:"default_profile"`
	ClickThroughDefault bool              `json:"click_through_default"`
	ShowToolbar         bool              `json:"show_toolbar"`
	BlurPx              int               `json:"blur_px"`
	BgOpacity           float64           `json:"bg_opacity"`
	CoverOpacity        float64           `json:"cover_opacity"`
	FontSizeZH          int               `json:"font_size_zh"`
	FontSizeTR          int               `json:"font_size_tr"`
	WatchClipboard      bool              `json:"watch_clipboard"`
	SaveCaptureThumb    bool              `json:"save_capture_thumb"`
	EnableEvdevHotkeys  bool              `json:"enable_evdev_hotkeys"`
	Hotkeys             map[string]string `json:"hotkeys"`
}

// DefaultHotkeys returns safe global default keybindings (zero overlap with system Alt+F4).
func DefaultHotkeys() map[string]string {
	return map[string]string{
		"capture_full":       "[",
		"capture":            "]",
		"toggle_visible":     "Alt+Shift+C",
		"toggle_auto":        "Alt+Shift+A",
		"toggle_mode":        "Alt+Shift+M",
		"toggle_xray":        "Alt+Shift+X",
		"toggle_interactive": "Alt+Shift+I",
		"prev_word":          "Alt+Shift+Left",
		"next_word":          "Alt+Shift+Right",
		"prev_line":          "Alt+Shift+Up",
		"next_line":          "Alt+Shift+Down",
		"mine_word":          "Alt+Shift+S",
		"mine_hanzi":         "Alt+Shift+H",
		"play_audio":         "Alt+Shift+P",
		"cycle_lang":         "Alt+Shift+L",
		"select_region":      "Alt+Shift+R",
	}
}

// DefaultHUDConfig returns a frameless frosted-blur, passive click-through default configuration.
func DefaultHUDConfig() HUDConfig {
	return HUDConfig{
		DefaultProfile:      "default",
		ClickThroughDefault: true,
		ShowToolbar:         false,
		BlurPx:              14,
		BgOpacity:           0.36,
		CoverOpacity:        0.88,
		FontSizeZH:          26,
		FontSizeTR:          15,
		WatchClipboard:      false,
		SaveCaptureThumb:    true,
		EnableEvdevHotkeys:  false,
		Hotkeys:             DefaultHotkeys(),
	}
}

// Normalize clamps numeric visual settings and fills missing default hotkeys cleanly.
func (c HUDConfig) Normalize() HUDConfig {
	c.DefaultProfile = strings.TrimSpace(c.DefaultProfile)
	if c.DefaultProfile == "" {
		c.DefaultProfile = "default"
	}
	if c.BlurPx < 0 {
		c.BlurPx = 0
	} else if c.BlurPx > 32 {
		c.BlurPx = 32
	}
	if c.BgOpacity < 0 {
		c.BgOpacity = 0
	} else if c.BgOpacity > 0.95 {
		c.BgOpacity = 0.95
	}
	if c.CoverOpacity < 0.3 {
		c.CoverOpacity = 0.3
	} else if c.CoverOpacity > 0.98 {
		c.CoverOpacity = 0.98
	}
	if c.FontSizeZH < 16 {
		c.FontSizeZH = 16
	} else if c.FontSizeZH > 48 {
		c.FontSizeZH = 48
	}
	if c.FontSizeTR < 11 {
		c.FontSizeTR = 11
	} else if c.FontSizeTR > 28 {
		c.FontSizeTR = 28
	}

	merged := DefaultHotkeys()
	for k, v := range c.Hotkeys {
		act := NormalizeAction(k)
		if act == "" {
			continue
		}
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			merged[act] = ""
			continue
		}
		if parsed, err := ParseKeyCombo(trimmed); err == nil {
			merged[act] = parsed.String()
		}
	}
	c.Hotkeys = merged
	return c
}

// KeyCombo represents a parsed keyboard shortcut mapped to Linux evdev keycodes.
type KeyCombo struct {
	Ctrl    bool
	Alt     bool
	Shift   bool
	Super   bool
	KeyCode uint16
	KeyName string
}

// String formats a canonical combo string like "Ctrl+Alt+Shift+Left".
func (k KeyCombo) String() string {
	var parts []string
	if k.Ctrl {
		parts = append(parts, "Ctrl")
	}
	if k.Alt {
		parts = append(parts, "Alt")
	}
	if k.Shift {
		parts = append(parts, "Shift")
	}
	if k.Super {
		parts = append(parts, "Super")
	}
	if k.KeyName != "" {
		parts = append(parts, k.KeyName)
	}
	return strings.Join(parts, "+")
}

// KeyCode table matching <linux/input-event-codes.h>.
var evdevKeyMap = map[string]struct {
	code uint16
	name string
}{
	"ESC": {1, "Esc"}, "ESCAPE": {1, "Esc"},
	"1": {2, "1"}, "2": {3, "2"}, "3": {4, "3"}, "4": {5, "4"}, "5": {6, "5"},
	"6": {7, "6"}, "7": {8, "7"}, "8": {9, "8"}, "9": {10, "9"}, "0": {11, "0"},
	"TAB": {15, "Tab"},
	"Q": {16, "Q"}, "W": {17, "W"}, "E": {18, "E"}, "R": {19, "R"}, "T": {20, "T"},
	"Y": {21, "Y"}, "U": {22, "U"}, "I": {23, "I"}, "O": {24, "O"}, "P": {25, "P"},
	"ENTER": {28, "Enter"}, "RETURN": {28, "Enter"},
	"A": {30, "A"}, "S": {31, "S"}, "D": {32, "D"}, "F": {33, "F"}, "G": {34, "G"},
	"H": {35, "H"}, "J": {36, "J"}, "K": {37, "K"}, "L": {38, "L"},
	"Z": {44, "Z"}, "X": {45, "X"}, "C": {46, "C"}, "V": {47, "V"}, "B": {48, "B"},
	"N": {49, "N"}, "M": {50, "M"},
	"-": {12, "-"}, "MINUS": {12, "-"},
	"=": {13, "="}, "EQUAL": {13, "="},
	"[": {26, "["}, "LEFTBRACKET": {26, "["}, "LBRACKET": {26, "["}, "BRACKETLEFT": {26, "["},
	"]": {27, "]"}, "RIGHTBRACKET": {27, "]"}, "RBRACKET": {27, "]"}, "BRACKETRIGHT": {27, "]"},
	";": {39, ";"}, "SEMICOLON": {39, ";"},
	"'": {40, "'"}, "APOSTROPHE": {40, "'"},
	"`": {41, "`"}, "GRAVE": {41, "`"},
	"\\": {43, "\\"}, "BACKSLASH": {43, "\\"},
	",": {51, ","}, "COMMA": {51, ","},
	".": {52, "."}, "DOT": {52, "."},
	"/": {53, "/"}, "SLASH": {53, "/"},
	"SPACE": {57, "Space"},
	"F1": {59, "F1"}, "F2": {60, "F2"}, "F3": {61, "F3"}, "F4": {62, "F4"},
	"F5": {63, "F5"}, "F6": {64, "F6"}, "F7": {65, "F7"}, "F8": {66, "F8"},
	"F9": {67, "F9"}, "F10": {68, "F10"}, "F11": {87, "F11"}, "F12": {88, "F12"},
	"UP": {103, "Up"}, "LEFT": {105, "Left"}, "RIGHT": {106, "Right"}, "DOWN": {108, "Down"},
}

// ParseKeyCombo parses human-readable combinations like "Alt+Shift+C" or "Ctrl+Left".
func ParseKeyCombo(raw string) (KeyCombo, error) {
	var out KeyCombo
	parts := strings.Split(strings.TrimSpace(raw), "+")
	if len(parts) == 0 || (len(parts) == 1 && parts[0] == "") {
		return out, errors.New("atalho vazio")
	}
	for _, part := range parts {
		tok := strings.ToUpper(strings.TrimSpace(part))
		switch tok {
		case "":
			return out, fmt.Errorf("atalho inválido %q", raw)
		case "CTRL", "CONTROL", "LCTRL", "RCTRL":
			out.Ctrl = true
		case "ALT", "LALT", "RALT", "META":
			out.Alt = true
		case "SHIFT", "LSHIFT", "RSHIFT":
			out.Shift = true
		case "SUPER", "WIN", "LOGO", "MOD4":
			out.Super = true
		default:
			spec, ok := evdevKeyMap[tok]
			if !ok {
				return out, fmt.Errorf("tecla não suportada %q em %q", part, raw)
			}
			if out.KeyCode != 0 {
				return out, fmt.Errorf("múltiplas teclas principais em %q", raw)
			}
			out.KeyCode = spec.code
			out.KeyName = spec.name
		}
	}
	if out.KeyCode == 0 {
		return out, fmt.Errorf("nenhuma tecla principal encontrada em %q", raw)
	}
	return out, nil
}

// ConfigStore persists global HUDConfig atomically to `data/local/game_hud_config.json`.
type ConfigStore struct {
	mu   sync.Mutex
	path string
	cfg  HUDConfig
}

// OpenConfigStore loads or initializes HUDConfig from path.
func OpenConfigStore(path string) (*ConfigStore, error) {
	if strings.TrimSpace(path) == "" {
		path = filepath.Join("data/local", "game_hud_config.json")
	}
	cs := &ConfigStore{
		path: path,
		cfg:  DefaultHUDConfig(),
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cs, nil
	}
	if err != nil {
		return nil, fmt.Errorf("falha ao ler config HUD %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		loaded := DefaultHUDConfig()
		if err := json.Unmarshal(raw, &loaded); err != nil {
			return nil, fmt.Errorf("falha ao parsear config HUD %s: %w", path, err)
		}
		cs.cfg = loaded.Normalize()
	}
	return cs, nil
}

// Path returns the filesystem path for game_hud_config.json.
func (s *ConfigStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Get returns a copy of the current normalized HUDConfig.
func (s *ConfigStore) Get() HUDConfig {
	if s == nil {
		return DefaultHUDConfig()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Normalize()
}

// Save writes cfg atomically on disk and returns the normalized result.
func (s *ConfigStore) Save(cfg HUDConfig) (HUDConfig, error) {
	cfg = cfg.Normalize()
	if s == nil {
		return cfg, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg

	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return cfg, fmt.Errorf("falha ao criar diretório %s: %w", dir, err)
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return cfg, fmt.Errorf("falha ao serializar config HUD: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return cfg, fmt.Errorf("falha ao gravar %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return cfg, fmt.Errorf("falha ao mover %s -> %s: %w", tmp, s.path, err)
	}
	return cfg, nil
}

// SortedHotkeyEntries returns ordered (action, combo) pairs for deterministic rendering.
func SortedHotkeyEntries(hotkeys map[string]string) []string {
	keys := make([]string, 0, len(hotkeys))
	for k := range hotkeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
