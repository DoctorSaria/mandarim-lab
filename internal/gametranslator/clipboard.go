package gametranslator

import (
	"bufio"
	"context"
	"log"
	"os/exec"
	"strings"
	"sync"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// ClipboardWatcher monitors Wayland clipboard changes (for Visual Novels / external hooks)
// using `wl-paste --no-newline --watch` when enabled in HUDConfig.
type ClipboardWatcher struct {
	mu      sync.RWMutex
	enabled bool
	last    string
	onText  func(ctx context.Context, text string)
}

// NewClipboardWatcher builds a clipboard watcher controlled by HUDConfig.WatchClipboard.
func NewClipboardWatcher(enabled bool, onText func(ctx context.Context, text string)) *ClipboardWatcher {
	return &ClipboardWatcher{
		enabled: enabled,
		onText:  onText,
	}
}

// SetEnabled dynamically pauses or resumes forwarding clipboard subtitles.
func (w *ClipboardWatcher) SetEnabled(enabled bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.enabled = enabled
	w.mu.Unlock()
}

// Run watches the Wayland clipboard until the context is canceled.
func (w *ClipboardWatcher) Run(ctx context.Context) {
	if w == nil || w.onText == nil {
		return
	}
	if _, err := exec.LookPath("wl-paste"); err != nil {
		return
	}
	w.loop(ctx)
}

func (w *ClipboardWatcher) loop(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wl-paste", "--type", "text/plain", "--watch", "sh", "-c", "printf '%s\\n' \"$(tr '\\n' ' ')\"")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("[hud-clipboard] aviso ao iniciar wl-paste: %v", err)
		return
	}
	defer func() {
		cancel()       // Also close the process if scanning stops before cancellation.
		_ = cmd.Wait() // Expected to exit from cancellation or when clipboard monitoring ends.
	}()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 16*1024), 128*1024)
	for sc.Scan() {
		w.mu.RLock()
		on := w.enabled
		last := w.last
		w.mu.RUnlock()
		if !on {
			continue
		}
		txt := strings.TrimSpace(sc.Text())
		if txt == "" || txt == last || !containsAnyHanzi(txt) {
			continue
		}
		w.mu.Lock()
		w.last = txt
		w.mu.Unlock()
		w.onText(ctx, txt)
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		log.Printf("[hud-clipboard] leitura interrompida: %v", err)
	}
}

func containsAnyHanzi(s string) bool {
	for _, r := range s {
		if domain.IsHanzi(r) {
			return true
		}
	}
	return false
}
