//go:build linux

package gametranslator

import (
	"context"
	"encoding/binary"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const (
	evKey          uint16 = 1
	keyLeftCtrl    uint16 = 29
	keyRightCtrl   uint16 = 97
	keyLeftShift   uint16 = 42
	keyRightShift  uint16 = 54
	keyLeftAlt     uint16 = 56
	keyRightAlt    uint16 = 100
	keyLeftMeta    uint16 = 125
	keyRightMeta   uint16 = 126
	inputEventSize        = 24
)

type bindingEntry struct {
	action string
	combo  KeyCombo
}

// EvdevHotkeyListener listens globally to Linux `/dev/input/event*` keyboards without X11 grabs or CGO.
type EvdevHotkeyListener struct {
	mu       sync.RWMutex
	enabled  bool
	bindings []bindingEntry
	onAction func(action string)
}

// NewEvdevHotkeyListener builds a listener initialized with cfg.
func NewEvdevHotkeyListener(cfg HUDConfig, onAction func(action string)) *EvdevHotkeyListener {
	l := &EvdevHotkeyListener{onAction: onAction}
	l.UpdateConfig(cfg)
	return l
}

// UpdateConfig hot-reloads active hotkeys cleanly without restarting readers.
func (l *EvdevHotkeyListener) UpdateConfig(cfg HUDConfig) {
	if l == nil {
		return
	}
	norm := cfg.Normalize()
	var list []bindingEntry
	for act, rawCombo := range norm.Hotkeys {
		if rawCombo == "" {
			continue
		}
		kc, err := ParseKeyCombo(rawCombo)
		if err != nil {
			continue
		}
		list = append(list, bindingEntry{action: act, combo: kc})
	}
	l.mu.Lock()
	l.enabled = norm.EnableEvdevHotkeys
	l.bindings = list
	l.mu.Unlock()
}

// Run opens readable `/dev/input/event*` devices and waits for all readers to close.
func (l *EvdevHotkeyListener) Run(ctx context.Context) {
	if l == nil || l.onAction == nil {
		return
	}
	matches, err := filepath.Glob("/dev/input/event*")
	if err != nil || len(matches) == 0 {
		return
	}

	var files []*os.File
	for _, devPath := range matches {
		f, err := os.OpenFile(devPath, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			continue
		}
		files = append(files, f)
	}

	if len(files) == 0 {
		log.Printf("[hud-hotkeys] sem leitura direta em /dev/input/event* (normal no Linux sem grupo 'input'). Use os atalhos no COSMIC com 'mandarim-hud ctl <cmd>', o painel /control, ou opcionalmente rode: sudo usermod -aG input $USER")
		return
	}

	log.Printf("[hud-hotkeys] evdev ativo em %d dispositivo(s) de entrada", len(files))

	stop := context.AfterFunc(ctx, func() {
		for _, f := range files {
			_ = f.Close() // Closing a reader that already returned is harmless.
		}
	})
	defer stop()

	var readers sync.WaitGroup
	for _, f := range files {
		readers.Go(func() { l.readDeviceLoop(ctx, f) })
	}
	readers.Wait()
}

func (l *EvdevHotkeyListener) readDeviceLoop(ctx context.Context, f *os.File) {
	defer f.Close()

	var (
		buf    [inputEventSize]byte
		mods   [256]bool
		lastAt time.Time
	)

	for {
		if ctx.Err() != nil {
			return
		}
		if _, err := io.ReadFull(f, buf[:]); err != nil {
			return
		}

		evType := binary.LittleEndian.Uint16(buf[16:18])
		code := binary.LittleEndian.Uint16(buf[18:20])
		val := int32(binary.LittleEndian.Uint32(buf[20:24]))
		if evType != evKey {
			continue
		}

		if int(code) < len(mods) && isModifierCode(code) {
			mods[code] = val != 0
			continue
		}

		if val != 1 {
			continue // trigger only on initial key-down (ignore release/auto-repeat)
		}

		ctrl := mods[keyLeftCtrl] || mods[keyRightCtrl]
		alt := mods[keyLeftAlt] || mods[keyRightAlt]
		shift := mods[keyLeftShift] || mods[keyRightShift]
		super := mods[keyLeftMeta] || mods[keyRightMeta]

		l.mu.RLock()
		enabled := l.enabled
		var matched string
		if enabled {
			for _, b := range l.bindings {
				if b.combo.KeyCode == code &&
					b.combo.Ctrl == ctrl &&
					b.combo.Alt == alt &&
					b.combo.Shift == shift &&
					b.combo.Super == super {
					matched = b.action
					break
				}
			}
		}
		l.mu.RUnlock()

		if matched != "" && time.Since(lastAt) > 120*time.Millisecond {
			lastAt = time.Now()
			l.onAction(matched)
		}
	}
}

func isModifierCode(code uint16) bool {
	switch code {
	case keyLeftCtrl, keyRightCtrl, keyLeftShift, keyRightShift,
		keyLeftAlt, keyRightAlt, keyLeftMeta, keyRightMeta:
		return true
	default:
		return false
	}
}
