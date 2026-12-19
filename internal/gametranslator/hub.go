package gametranslator

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/localdb"
	"github.com/rubuska/mandarim-lab/internal/supabase"
	"github.com/rubuska/mandarim-lab/internal/translator"
)

//go:embed ui/*
var uiFS embed.FS

const maxSubtitleHistory = 30

// SubtitleBlock represents one spatially positioned Chinese text box for in-place AR overlay rendering.
type SubtitleBlock struct {
	Text         string                    `json:"text"`
	X            int                       `json:"x"`
	Y            int                       `json:"y"`
	W            int                       `json:"w"`
	H            int                       `json:"h"`
	NX           float64                   `json:"nx"`
	NY           float64                   `json:"ny"`
	NW           float64                   `json:"nw"`
	NH           float64                   `json:"nh"`
	Confidence   float64                   `json:"confidence,omitempty"`
	Translation  *domain.TranslationResult `json:"translation,omitempty"`
	TranslateErr string                    `json:"translate_err,omitempty"`
	Analysis     *dictionary.AnalyzeResult `json:"analysis,omitempty"`
}

// SubtitleEvent represents a processed subtitle update pushed to the overlay via SSE.
type SubtitleEvent struct {
	Seq          uint64                    `json:"seq"`
	Timestamp    time.Time                 `json:"timestamp"`
	Source       string                    `json:"source"`
	Text         string                    `json:"text"`
	Translation  *domain.TranslationResult `json:"translation,omitempty"`
	TranslateErr string                    `json:"translate_err,omitempty"`
	Analysis     *dictionary.AnalyzeResult `json:"analysis,omitempty"`
	Blocks       []SubtitleBlock           `json:"blocks,omitempty"`
	ImageWidth   int                       `json:"image_width,omitempty"`
	ImageHeight  int                       `json:"image_height,omitempty"`
}

// HUDUIState captures live runtime interaction & cursor-free selection state.
type HUDUIState struct {
	Interactive      bool `json:"interactive"`
	Visible          bool `json:"visible"`
	SelectedTokenIdx int  `json:"selected_token_idx"`
	SelectedHanziIdx int  `json:"selected_hanzi_idx"`
	HistoryCount     int  `json:"history_count"`
	HistoryIndex     int  `json:"history_index"`
}

// ActionResult summarizes the outcome of a global hotkey or `mandarim-hud ctl` command.
type ActionResult struct {
	Action      string      `json:"action"`
	OK          bool        `json:"ok"`
	Message     string      `json:"message,omitempty"`
	CapturePath string      `json:"capture_path,omitempty"`
	HUDUI       HUDUIState  `json:"hud_ui"`
	Profile     GameProfile `json:"profile"`
}

// StateSnapshot summarizes active profile, config, runtime UI state, latest subtitle, and local offline status.
type StateSnapshot struct {
	Profile       GameProfile                 `json:"profile"`
	Config        HUDConfig                   `json:"config"`
	HUDUI         HUDUIState                  `json:"hud_ui"`
	Actions       []ActionSpec                `json:"actions"`
	Subtitle      *SubtitleEvent              `json:"subtitle,omitempty"`
	Providers     []translator.ProviderStatus `json:"providers"`
	OCRAvailable  bool                        `json:"ocr_available"`
	OCRMessage    string                      `json:"ocr_message,omitempty"`
	PendingOutbox int                         `json:"pending_outbox"`
}

// HubConfig holds dependencies for constructing an offline-first Game Translator Hub.
type HubConfig struct {
	Store          *localdb.Store
	UserID         string
	Engine         *dictionary.Engine
	Translator     *translator.Router
	Capturer       Capturer
	OCR            OCRClient
	ProfileStore   *ProfileStore
	ConfigStore    *ConfigStore
	Initial        GameProfile
	InitialConfig  HUDConfig
	HasInitialCfg  bool
	MediaDir       string
	OnConfigChange func(HUDConfig)
	OnQuit         func()
}

// Hub coordinates offline local-first SQLite queries, 3-layer analysis, CTranslate2 translation,
// hybrid OCR capture, global actions, and the Wayland Layer-Shell webview overlay.
type Hub struct {
	store          *localdb.Store
	userID         string
	engine         *dictionary.Engine
	tr             *translator.Router
	capturer       Capturer
	ocr            OCRClient
	profiles       *ProfileStore
	cfgStore       *ConfigStore
	mediaDir       string
	onConfigChange func(HUDConfig)
	onQuit         func()

	profileWrite      sync.Mutex
	translateWake     chan struct{}
	ocrSlot           chan struct{}
	manualSlot        chan struct{}
	mu                sync.RWMutex
	translateRevision uint64
	captureRevision   uint64
	manualCaptures    int
	autoCancel        context.CancelFunc
	profile           GameProfile
	hudCfg            HUDConfig
	interactive       bool
	visible           bool
	monitor           Region
	selectedTokenIdx  int
	selectedHanziIdx  int
	history           []SubtitleEvent
	historyIdx        int
	latest            *SubtitleEvent
	seq               uint64
	knownSnapshot     *dictionary.UserKnownSnapshot
	lastCapturePNG    []byte

	subMu       sync.Mutex
	subscribers map[chan sseMessage]struct{}
}

type sseMessage struct {
	event string
	data  string
}

// NewHub initializes a Game Translator Hub backed purely by local SQLite + RAM dictionary.
func NewHub(cfg HubConfig) (*Hub, error) {
	if cfg.Store == nil {
		return nil, errors.New("gametranslator.Hub requer *localdb.Store")
	}
	if cfg.Engine == nil {
		return nil, errors.New("gametranslator.Hub requer *dictionary.Engine")
	}

	prof := cfg.Initial.Normalize()
	if cfg.ProfileStore != nil {
		loaded := cfg.ProfileStore.Get(prof.GameID)
		if cfg.Initial.Region.IsValid() {
			loaded.Region = cfg.Initial.Region
		}
		if cfg.Initial.OverlayMode != "" {
			loaded.OverlayMode = cfg.Initial.OverlayMode
		}
		if cfg.Initial.ToLang != "" {
			loaded.ToLang = cfg.Initial.ToLang
		}
		if cfg.Initial.XRayMode != "" {
			loaded.XRayMode = cfg.Initial.XRayMode
		}
		if cfg.Initial.TranslatorProvider != "" {
			loaded.TranslatorProvider = cfg.Initial.TranslatorProvider
		}
		if cfg.Initial.ModelProfile != "" {
			loaded.ModelProfile = cfg.Initial.ModelProfile
		}
		prof = loaded.Normalize()
	}

	hudCfg := DefaultHUDConfig()
	if cfg.ConfigStore != nil {
		hudCfg = cfg.ConfigStore.Get()
	}
	if cfg.HasInitialCfg {
		hudCfg = cfg.InitialConfig.Normalize()
	}

	h := &Hub{
		store:            cfg.Store,
		userID:           cfg.UserID,
		engine:           cfg.Engine,
		tr:               cfg.Translator,
		capturer:         cfg.Capturer,
		ocr:              cfg.OCR,
		profiles:         cfg.ProfileStore,
		cfgStore:         cfg.ConfigStore,
		mediaDir:         cfg.MediaDir,
		onConfigChange:   cfg.OnConfigChange,
		onQuit:           cfg.OnQuit,
		profile:          prof,
		hudCfg:           hudCfg,
		interactive:      !hudCfg.ClickThroughDefault,
		visible:          true,
		selectedTokenIdx: -1,
		selectedHanziIdx: 0,
		historyIdx:       -1,
		subscribers:      make(map[chan sseMessage]struct{}),
		translateWake:    make(chan struct{}, 1),
		ocrSlot:          make(chan struct{}, 1),
		manualSlot:       make(chan struct{}, 1),
	}
	if err := h.refreshKnownSnapshot(context.Background()); err != nil {
		log.Printf("[hud] aviso ao carregar knownSnapshot local: %v", err)
	}
	return h, nil
}

// Profile returns a thread-safe copy of the active GameProfile.
func (h *Hub) Profile() GameProfile {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.profile
}

// Config returns a thread-safe copy of the global HUDConfig.
func (h *Hub) Config() HUDConfig {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.hudCfg.Normalize()
}

// HUDUI returns a thread-safe snapshot of runtime interaction and selection state.
func (h *Hub) HUDUI() HUDUIState {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.hudUILocked()
}

func (h *Hub) hudUILocked() HUDUIState {
	return HUDUIState{
		Interactive:      h.interactive,
		Visible:          h.visible,
		SelectedTokenIdx: h.selectedTokenIdx,
		SelectedHanziIdx: h.selectedHanziIdx,
		HistoryCount:     len(h.history),
		HistoryIndex:     h.historyIdx,
	}
}

// Run owns the background capture and retranslation loops for the HUD lifetime.
func (h *Hub) Run(ctx context.Context) {
	var wg sync.WaitGroup
	if h.capturer != nil && h.ocr != nil {
		frames := make(chan capturedFrame, 1)
		retry := make(chan []uint8, 1)
		wg.Go(func() { h.captureLoop(ctx, frames, retry) })
		wg.Go(func() { h.recognizeFrames(ctx, frames, retry) })
	}
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.translateWake:
			h.mu.RLock()
			prev, prof, revision := h.latest, h.profile, h.translateRevision
			h.mu.RUnlock()
			if prev != nil {
				h.retranslateEvent(ctx, *prev, prof, revision)
			}
		}
	}
}

type capturedFrame struct {
	png       []byte
	signature []uint8
	region    Region
	full      bool
	auto      bool
	revision  uint64
}

func (h *Hub) captureLoop(ctx context.Context, frames chan capturedFrame, retry <-chan []uint8) {
	var (
		lastSig       []uint8
		pendingSig    []uint8
		pendingSince  time.Time
		unstableSince time.Time
		pendingPNG    []byte
		lastRegion    Region
		lastRevision  uint64
		retryAfter    time.Time
	)

	for {
		p := h.Profile()
		wait := time.Duration(p.PollIntervalMs) * time.Millisecond
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		h.mu.RLock()
		revision := h.captureRevision
		canCapture := h.autoCaptureEnabled(p)
		h.mu.RUnlock()
		if !canCapture || p.Region != lastRegion || revision != lastRevision {
			lastSig, pendingSig, pendingPNG = nil, nil, nil
			lastRegion, lastRevision = p.Region, revision
		}
		if !canCapture {
			continue
		}
		select {
		case rejected := <-retry:
			if slices.Equal(rejected, lastSig) {
				lastSig = nil
				retryAfter = time.Now().Add(time.Second)
			}
		default:
		}
		if time.Now().Before(retryAfter) {
			continue
		}

		capCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		pngBytes, err := h.capturer.CaptureRegion(capCtx, p.Region)
		cancel()
		if err != nil {
			continue
		}

		sig, err := ComputeFrameSignature(pngBytes)
		if err != nil {
			continue
		}

		if lastSig == nil {
			lastSig = sig
			offerFrame(frames, capturedFrame{png: pngBytes, signature: sig, region: p.Region, auto: true, revision: revision})
			continue
		}

		if !frameChanged(sig, lastSig) {
			pendingSig = nil
			pendingPNG = nil
			continue
		}

		now := time.Now()
		if pendingSig == nil {
			unstableSince = now
		}
		if pendingSig == nil || frameChanged(sig, pendingSig) {
			pendingSig = sig
			pendingPNG = pngBytes
			pendingSince = now
		}

		stabilize := time.Duration(p.StabilizeMs) * time.Millisecond
		// A moving background can keep resetting the stability timer.
		if now.Sub(pendingSince) < stabilize && now.Sub(unstableSince) < max(1200*time.Millisecond, 2*stabilize) {
			continue
		}

		lastSig = pendingSig
		chosen := pendingPNG
		pendingSig = nil
		pendingPNG = nil
		offerFrame(frames, capturedFrame{png: chosen, signature: lastSig, region: p.Region, auto: true, revision: revision})
	}
}

// The sampler never waits for OCR. With one producer, dropping the queued
// frame before sending its replacement always leaves space for the latest.
func offerFrame(frames chan capturedFrame, frame capturedFrame) {
	select {
	case frames <- frame:
	default:
		select {
		case <-frames:
		default:
		}
		frames <- frame
	}
}

func (h *Hub) autoCaptureEnabled(p GameProfile) bool {
	return h.visible && h.manualCaptures == 0 && p.AutoCapture && p.Region.IsValid() &&
		(p.OverlayMode != OverlayModeCover || p.CoverAutoCapture)
}

func (h *Hub) recognizeFrames(ctx context.Context, frames <-chan capturedFrame, retry chan<- []uint8) {
	var previous OCRResult
	var lastRegion Region
	var lastRevision uint64
	for {
		select {
		case <-ctx.Done():
			return
		case frame := <-frames:
			if frame.region != lastRegion || frame.revision != lastRevision {
				previous = OCRResult{}
				lastRegion, lastRevision = frame.region, frame.revision
			}
			next, err := h.processAutomaticFrame(ctx, frame, previous)
			if err != nil {
				if !errors.Is(err, context.Canceled) && ctx.Err() == nil {
					log.Printf("[hud] OCR automático falhou: %v", err)
					select {
					case retry <- frame.signature:
					default:
					}
				}
				continue
			}
			previous = next
		}
	}
}

func (h *Hub) processAutomaticFrame(ctx context.Context, frame capturedFrame, previous OCRResult) (OCRResult, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	h.mu.Lock()
	if !h.autoCaptureEnabled(h.profile) || h.profile.Region != frame.region || h.captureRevision != frame.revision {
		h.mu.Unlock()
		return previous, context.Canceled
	}
	h.autoCancel = cancel
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.autoCancel = nil
		h.mu.Unlock()
	}()
	ocrCtx, cancelOCR := context.WithTimeout(ctx, 8*time.Second)
	res, err := h.recognize(ocrCtx, frame.png)
	cancelOCR()
	if err != nil {
		return previous, err
	}
	if equivalentOCR(previous, res) {
		return previous, nil
	}
	event, err := h.processOCRResult(ctx, res, "ocr", frame)
	if err == nil && event != nil && event.TranslateErr != "" {
		return previous, errors.New(event.TranslateErr)
	}
	return res, err
}

func equivalentOCR(a, b OCRResult) bool {
	if a.ImageWidth != b.ImageWidth || a.ImageHeight != b.ImageHeight || len(a.Blocks) != len(b.Blocks) {
		return false
	}
	if len(a.Blocks) == 0 {
		return strings.Join(strings.Fields(a.Text), " ") == strings.Join(strings.Fields(b.Text), " ")
	}
	for i, old := range a.Blocks {
		next := b.Blocks[i]
		if old.X != next.X || old.Y != next.Y || old.W != next.W || old.H != next.H ||
			strings.Join(strings.Fields(old.Text), " ") != strings.Join(strings.Fields(next.Text), " ") ||
			isNoisySingleRune(old.Text, old.Confidence) != isNoisySingleRune(next.Text, next.Confidence) {
			return false
		}
	}
	return true
}

func (h *Hub) recognize(ctx context.Context, png []byte) (OCRResult, error) {
	select {
	case <-ctx.Done():
		return OCRResult{}, ctx.Err()
	case h.ocrSlot <- struct{}{}:
		defer func() { <-h.ocrSlot }()
	}
	return h.ocr.Recognize(ctx, png)
}

func (h *Hub) monitorRect() Region {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.monitor
}

// ProcessSubtitle runs 3-layer segmentation + translation, appends to history, and broadcasts to SSE listeners.
func (h *Hub) ProcessSubtitle(ctx context.Context, text, source string) (SubtitleEvent, error) {
	event, err := h.analyzeSubtitle(ctx, text, source)
	if err != nil {
		return SubtitleEvent{}, err
	}
	return h.appendSubtitleEvent(event), nil
}

func (h *Hub) analyzeSubtitle(ctx context.Context, text, source string) (SubtitleEvent, error) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return SubtitleEvent{}, fmt.Errorf("%w: legenda vazia", domain.ErrInvalidInput)
	}
	if source == "" {
		source = "external"
	}

	h.mu.RLock()
	prof := h.profile
	known := h.knownSnapshot
	h.mu.RUnlock()

	analysis := h.engine.Analyze(clean, 0, known)
	tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	trRes, trErrS := h.translateText(tCtx, clean, prof)
	cancel()

	ev := SubtitleEvent{
		Timestamp:    time.Now().UTC(),
		Source:       source,
		Text:         clean,
		Translation:  trRes,
		TranslateErr: trErrS,
		Analysis:     &analysis,
	}
	return ev, ctx.Err()
}

const maxARBlocks = 24

func (h *Hub) processOCRResult(ctx context.Context, res OCRResult, source string, frame capturedFrame) (*SubtitleEvent, error) {
	h.mu.RLock()
	prof := h.profile
	known := h.knownSnapshot
	mon := h.monitor
	h.mu.RUnlock()

	var filtered []OCRBlock
	for _, b := range res.Blocks {
		txt := strings.TrimSpace(b.Text)
		if txt == "" || b.W <= 0 || b.H <= 0 {
			continue
		}
		if prof.FromLang == "zh" {
			if !hasChineseRune(txt) || isNoisySingleRune(txt, b.Confidence) {
				continue
			}
		}
		b.Text = strings.Join(strings.Fields(txt), " ")
		filtered = append(filtered, b)
		if len(filtered) >= maxARBlocks {
			break
		}
	}

	if len(filtered) == 0 {
		if source == "full_ocr" && prof.FromLang == "zh" && len(res.Blocks) > 0 {
			return nil, nil
		}
		if strings.TrimSpace(res.Text) == "" {
			return nil, nil
		}
		ev, err := h.analyzeSubtitle(ctx, res.Text, source)
		if err != nil {
			return nil, err
		}
		return h.publishCapture(ctx, ev, frame)
	}

	trCtx, cancelTr := context.WithTimeout(ctx, 15*time.Second)
	defer cancelTr()

	blocks := make([]SubtitleBlock, 0, len(filtered))
	type blockTranslation struct {
		value *domain.TranslationResult
		err   string
	}
	translations := make([]blockTranslation, len(filtered))
	var wg sync.WaitGroup
	if h.tr != nil && prof.TranslatorProvider != translator.ProviderOff {
		wg.Go(func() {
			seen := make(map[string]blockTranslation)
			for i, block := range filtered {
				tr, ok := seen[block.Text]
				if !ok {
					tr.value, tr.err = h.translateText(trCtx, block.Text, prof)
					seen[block.Text] = tr
				}
				translations[i] = tr
			}
		})
	}
	var combinedTokens []dictionary.SegmentToken
	var textParts []string
	var trParts []string
	var firstTrRes *domain.TranslationResult
	var lastTrErr string

	for _, b := range filtered {
		blkAnalysis := h.engine.Analyze(b.Text, 0, known)
		combinedTokens = append(combinedTokens, blkAnalysis.Tokens...)
		textParts = append(textParts, b.Text)

		nx, ny, nw, nh := normalizeBlockRect(b, res.ImageWidth, res.ImageHeight, frame.region, mon, frame.full)
		blocks = append(blocks, SubtitleBlock{
			Text: b.Text, X: b.X, Y: b.Y, W: b.W, H: b.H,
			NX: nx, NY: ny, NW: nw, NH: nh, Confidence: b.Confidence, Analysis: &blkAnalysis,
		})
	}
	wg.Wait() // Each translation is read only after its producer has finished.
	for i, tr := range translations {
		blocks[i].Translation, blocks[i].TranslateErr = tr.value, tr.err
		if tr.value != nil && tr.value.TargetText != "" {
			if firstTrRes == nil {
				firstTrRes = tr.value
			}
			trParts = append(trParts, tr.value.TargetText)
		} else if tr.err != "" {
			lastTrErr = tr.err
		}
	}

	combinedText := strings.Join(textParts, "\n")
	var combinedTr *domain.TranslationResult
	if firstTrRes != nil {
		cp := *firstTrRes
		cp.SourceText = combinedText
		cp.TargetText = strings.Join(trParts, "\n")
		combinedTr = &cp
	}

	ev := SubtitleEvent{
		Timestamp:    time.Now().UTC(),
		Source:       source,
		Text:         combinedText,
		Translation:  combinedTr,
		TranslateErr: lastTrErr,
		Analysis: &dictionary.AnalyzeResult{
			Text:   combinedText,
			Tokens: combinedTokens,
		},
		Blocks:      blocks,
		ImageWidth:  res.ImageWidth,
		ImageHeight: res.ImageHeight,
	}
	return h.publishCapture(ctx, ev, frame)
}

func (h *Hub) publishCapture(ctx context.Context, ev SubtitleEvent, frame capturedFrame) (*SubtitleEvent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if frame.auto && (h.captureRevision != frame.revision || h.profile.Region != frame.region || !h.autoCaptureEnabled(h.profile)) {
		return nil, context.Canceled
	}
	h.lastCapturePNG = append([]byte(nil), frame.png...)
	stored := h.appendSubtitleLocked(ev)
	return &stored, nil
}

func (h *Hub) translateText(ctx context.Context, text string, prof GameProfile) (*domain.TranslationResult, string) {
	if h.tr == nil || prof.TranslatorProvider == translator.ProviderOff {
		return nil, ""
	}
	res, err := h.tr.TranslateWithOptions(ctx, translator.TranslateRequest{
		Text:     text,
		FromLang: prof.FromLang,
		ToLang:   prof.ToLang,
		Provider: prof.TranslatorProvider,
		Model:    prof.ModelProfile,
	})
	if err != nil {
		return nil, err.Error()
	}
	return &res, ""
}

func (h *Hub) appendSubtitleEvent(ev SubtitleEvent) SubtitleEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.appendSubtitleLocked(ev)
}

func (h *Hub) appendSubtitleLocked(ev SubtitleEvent) SubtitleEvent {
	h.seq++
	ev.Seq = h.seq
	h.latest = &ev
	if ev.Source != "retranslate" {
		if len(h.history) == 0 || h.history[len(h.history)-1].Text != ev.Text {
			if len(h.history) >= maxSubtitleHistory {
				copy(h.history, h.history[1:])
				h.history[len(h.history)-1] = ev
			} else {
				h.history = append(h.history, ev)
			}
		} else {
			h.history[len(h.history)-1] = ev
		}
		h.historyIdx = len(h.history) - 1
		h.selectedTokenIdx = -1
		h.selectedHanziIdx = 0
	}
	ui := h.hudUILocked()
	h.broadcast("subtitle", ev)
	h.broadcast("hud_ui", ui)
	return ev
}

func (h *Hub) retranslateEvent(ctx context.Context, prev SubtitleEvent, prof GameProfile, revision uint64) {
	tCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	blocks := append([]SubtitleBlock(nil), prev.Blocks...)
	var trParts []string
	var firstTrRes *domain.TranslationResult
	var lastTrErr string
	for i := range blocks {
		trRes, trErrS := h.translateText(tCtx, blocks[i].Text, prof)
		blocks[i].Translation = trRes
		blocks[i].TranslateErr = trErrS
		if trRes != nil && trRes.TargetText != "" {
			if firstTrRes == nil {
				cp := *trRes
				firstTrRes = &cp
			}
			trParts = append(trParts, trRes.TargetText)
		} else if trErrS != "" {
			lastTrErr = trErrS
		}
	}

	combinedTr := firstTrRes
	if len(blocks) == 0 {
		combinedTr, lastTrErr = h.translateText(tCtx, prev.Text, prof)
	} else if firstTrRes != nil {
		cp := *firstTrRes
		cp.SourceText = prev.Text
		cp.TargetText = strings.Join(trParts, "\n")
		combinedTr = &cp
	}

	next := prev
	next.Timestamp = time.Now().UTC()
	next.Source = "retranslate"
	next.Blocks = blocks
	next.Translation = combinedTr
	next.TranslateErr = lastTrErr
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() == nil && h.latest != nil && h.latest.Seq == prev.Seq && h.translateRevision == revision {
		h.appendSubtitleLocked(next)
	}
}

func normalizeBlockRect(b OCRBlock, imgW, imgH int, captureRegion, mon Region, isFull bool) (float64, float64, float64, float64) {
	if imgW <= 0 || imgH <= 0 {
		return 0, 0, 0, 0
	}
	if isFull {
		return clamp01(float64(b.X) / float64(imgW)),
			clamp01(float64(b.Y) / float64(imgH)),
			clamp01(float64(b.W) / float64(imgW)),
			clamp01(float64(b.H) / float64(imgH))
	}
	if captureRegion.IsValid() && mon.IsValid() {
		absX := float64(captureRegion.X) + (float64(b.X)/float64(imgW))*float64(captureRegion.W)
		absY := float64(captureRegion.Y) + (float64(b.Y)/float64(imgH))*float64(captureRegion.H)
		absW := (float64(b.W) / float64(imgW)) * float64(captureRegion.W)
		absH := (float64(b.H) / float64(imgH)) * float64(captureRegion.H)
		return clamp01((absX - float64(mon.X)) / float64(mon.W)),
			clamp01((absY - float64(mon.Y)) / float64(mon.H)),
			clamp01(absW / float64(mon.W)),
			clamp01(absH / float64(mon.H))
	}
	return clamp01(float64(b.X) / float64(imgW)),
		clamp01(float64(b.Y) / float64(imgH)),
		clamp01(float64(b.W) / float64(imgW)),
		clamp01(float64(b.H) / float64(imgH))
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func hasChineseRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func isNoisySingleRune(s string, conf float64) bool {
	return conf > 0 && conf < 0.65 && utf8.RuneCountInString(strings.TrimSpace(s)) == 1
}

// DispatchAction executes any global command (`evdev`, `mandarim-hud ctl`, or `/control`) safely.
func (h *Hub) DispatchAction(ctx context.Context, rawAction string) (ActionResult, error) {
	act := NormalizeAction(rawAction)
	if act == "" {
		return ActionResult{Action: rawAction, OK: false}, fmt.Errorf("%w: ação desconhecida %q", domain.ErrInvalidInput, rawAction)
	}

	out := ActionResult{
		Action:  act,
		OK:      true,
		Profile: h.Profile(),
		HUDUI:   h.HUDUI(),
	}

	switch act {
	case "capture":
		ev, err := h.captureOnce(ctx)
		if err != nil {
			return out, err
		}
		if ev == nil {
			out.Message = "Nenhum texto chinês reconhecido na região"
		} else {
			out.Message = "Capturado: " + ev.Text
		}

	case "capture_full":
		ev, err := h.captureFullOnce(ctx)
		if err != nil {
			return out, err
		}
		if ev == nil {
			out.Message = "Nenhum texto chinês reconhecido na tela"
		} else {
			out.Message = "Tela capturada: " + ev.Text
		}

	case "toggle_auto":
		next, err := h.saveProfileTransform(func(p GameProfile) GameProfile {
			p.AutoCapture = !p.AutoCapture
			return p
		})
		if err != nil {
			return out, err
		}
		out.Profile = next
		if next.AutoCapture {
			out.Message = "Auto-OCR ativado"
		} else {
			out.Message = "Auto-OCR pausado"
		}

	case "toggle_mode":
		next, err := h.saveProfileTransform(func(p GameProfile) GameProfile {
			switch p.OverlayMode {
			case OverlayModeAbove:
				p.OverlayMode = OverlayModeCover
			case OverlayModeCover:
				p.OverlayMode = OverlayModeInPlace
			default:
				p.OverlayMode = OverlayModeAbove
			}
			return p
		})
		if err != nil {
			return out, err
		}
		out.Profile = next
		out.Message = "Modo visual: " + next.OverlayMode

	case "toggle_xray":
		next, err := h.saveProfileTransform(func(p GameProfile) GameProfile {
			switch p.XRayMode {
			case "grammar":
				p.XRayMode = "srs"
			case "srs":
				p.XRayMode = "off"
			default:
				p.XRayMode = "grammar"
			}
			return p
		})
		if err != nil {
			return out, err
		}
		out.Profile = next
		out.Message = "Raio-X: " + next.XRayMode

	case "cycle_lang":
		next, err := h.saveProfileTransform(func(p GameProfile) GameProfile {
			switch {
			case p.TranslatorProvider == translator.ProviderOff:
				p.TranslatorProvider = translator.ProviderLocalCT2
				p.FromLang = "zh"
				p.ToLang = "en"
				p.ModelProfile = "opus-mt-zh-en"
			case p.FromLang == "zh" && p.ToLang == "en":
				p.FromLang = "zh"
				p.ToLang = "pt"
				p.ModelProfile = "nllb-600m"
			default:
				p.TranslatorProvider = translator.ProviderOff
			}
			return p
		})
		if err != nil {
			return out, err
		}
		out.Profile = next
		if next.TranslatorProvider == translator.ProviderOff {
			out.Message = "Tradutor: Desligado (Só Dicionário)"
		} else {
			out.Message = fmt.Sprintf("Tradução: %s → %s", strings.ToUpper(next.FromLang), strings.ToUpper(next.ToLang))
		}

	case "select_region":
		if h.capturer == nil {
			return out, fmt.Errorf("%w: seletor de região indisponível", domain.ErrInvalidInput)
		}
		reg, err := h.capturer.SelectRegion(ctx)
		if err != nil {
			return out, err
		}
		next, err := h.saveProfileTransform(func(p GameProfile) GameProfile {
			p.Region = reg
			return p
		})
		if err != nil {
			return out, err
		}
		out.Profile = next
		out.Message = "Região: " + reg.GrimGeometry()

	case "toggle_interactive":
		h.mu.Lock()
		h.interactive = !h.interactive
		ui := h.hudUILocked()
		h.mu.Unlock()
		h.broadcast("hud_ui", ui)
		out.HUDUI = ui
		if ui.Interactive {
			out.Message = "Modo Clicável ativado"
		} else {
			out.Message = "Modo Passivo (Click-through)"
		}

	case "toggle_visible":
		h.mu.Lock()
		h.visible = !h.visible
		ui := h.hudUILocked()
		h.mu.Unlock()
		h.broadcast("hud_ui", ui)
		out.HUDUI = ui
		if ui.Visible {
			out.Message = "HUD ativado"
		} else {
			out.Message = "HUD desativado (captura pausada)"
		}

	case "prev_word", "next_word":
		dir := 1
		if act == "prev_word" {
			dir = -1
		}
		ui, tokText := h.stepSelectedWord(dir)
		h.broadcast("hud_ui", ui)
		out.HUDUI = ui
		if tokText == "" {
			out.Message = "Sem palavra chinesa na legenda"
		} else {
			out.Message = "Selecionado: " + tokText
		}

	case "clear_selection":
		h.mu.Lock()
		h.selectedTokenIdx = -1
		h.selectedHanziIdx = 0
		ui := h.hudUILocked()
		h.mu.Unlock()
		h.broadcast("hud_ui", ui)
		out.HUDUI = ui

	case "clear":
		h.mu.Lock()
		h.latest = nil
		h.selectedTokenIdx = -1
		h.selectedHanziIdx = 0
		ui := h.hudUILocked()
		h.mu.Unlock()
		h.broadcast("subtitle", SubtitleEvent{})
		h.broadcast("hud_ui", ui)
		out.HUDUI = ui
		out.Message = "Tela limpa"

	case "prev_line", "next_line":
		dir := 1
		if act == "prev_line" {
			dir = -1
		}
		ev, ui := h.stepHistory(dir)
		if ev != nil {
			h.broadcast("subtitle", *ev)
			h.broadcast("hud_ui", ui)
			out.HUDUI = ui
			out.Message = fmt.Sprintf("Histórico %d/%d: %s", ui.HistoryIndex+1, ui.HistoryCount, ev.Text)
		} else {
			out.Message = "Histórico vazio"
		}

	case "mine_word":
		word, res, capPath, err := h.mineActiveWord(ctx)
		if err != nil {
			return out, err
		}
		out.CapturePath = capPath
		extra := ""
		if len(res.EnqueuedHanzi) > 0 {
			extra = " (+ Hanzi: " + strings.Join(res.EnqueuedHanzi, " ") + ")"
		}
		out.Message = fmt.Sprintf("Palavra %q salva offline!%s", word, extra)
		out.HUDUI = h.HUDUI()

	case "mine_hanzi":
		lit, _, capPath, err := h.mineActiveHanzi(ctx)
		if err != nil {
			return out, err
		}
		out.CapturePath = capPath
		out.Message = fmt.Sprintf("Hanzi %s salvo offline!", lit)
		out.HUDUI = h.HUDUI()

	case "play_audio":
		audioURL, ttsText := h.resolveSelectedAudio()
		if audioURL == "" && ttsText == "" {
			return out, fmt.Errorf("%w: nenhuma palavra ou legenda ativa", domain.ErrInvalidInput)
		}
		h.broadcast("play_audio", map[string]string{
			"audio_url": audioURL,
			"text":      ttsText,
		})
		out.Message = "Reproduzindo áudio: " + ttsText

	case "quit":
		out.Message = "Encerrando HUD"
		h.broadcast("host_cmd", map[string]any{"type": "close"})
		if h.onQuit != nil {
			h.onQuit()
		}
	}

	if out.Message != "" {
		h.broadcast("toast", map[string]string{
			"text": out.Message,
			"kind": "ok",
		})
	}
	return out, nil
}

func (h *Hub) captureOnce(ctx context.Context) (*SubtitleEvent, error) {
	p := h.Profile()
	if !p.Region.IsValid() {
		return nil, fmt.Errorf("%w: selecione a área da legenda primeiro (Região)", domain.ErrInvalidInput)
	}
	hide := p.OverlayMode == OverlayModeCover || p.OverlayMode == OverlayModeInPlace
	return h.captureFrameAndProcess(ctx, "manual_ocr", hide, p.Region, false, func(cctx context.Context) ([]byte, error) {
		return h.capturer.CaptureRegion(cctx, p.Region)
	})
}

func (h *Hub) captureFullOnce(ctx context.Context) (*SubtitleEvent, error) {
	mon := h.monitorRect()
	return h.captureFrameAndProcess(ctx, "full_ocr", h.HUDUI().Visible, mon, true, func(cctx context.Context) ([]byte, error) {
		if mon.IsValid() {
			return h.capturer.CaptureRegion(cctx, mon)
		}
		return h.capturer.CaptureFullScreen(cctx)
	})
}

func (h *Hub) captureFrameAndProcess(ctx context.Context, source string, hideOverlay bool, captureRegion Region, isFull bool, fn func(context.Context) ([]byte, error)) (*SubtitleEvent, error) {
	if h.capturer == nil || h.ocr == nil {
		return nil, fmt.Errorf("%w: captura OCR indisponível neste modo", domain.ErrInvalidInput)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case h.manualSlot <- struct{}{}:
		defer func() { <-h.manualSlot }()
	}
	h.mu.Lock()
	h.manualCaptures++
	h.captureRevision++
	if h.autoCancel != nil {
		h.autoCancel()
	}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.manualCaptures--
		h.mu.Unlock()
	}()
	pngBytes, err := func() ([]byte, error) {
		if hideOverlay {
			h.broadcast("host_cmd", map[string]any{"type": "hide_for_capture"})
			defer h.broadcast("host_cmd", map[string]any{"type": "show_after_capture"})
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(95 * time.Millisecond):
			}
		}
		return fn(ctx)
	}()
	if err != nil {
		return nil, err
	}
	res, err := h.recognize(ctx, pngBytes)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(res.Text)
	if text == "" && len(res.Blocks) == 0 {
		return nil, nil
	}
	return h.processOCRResult(ctx, res, source, capturedFrame{png: pngBytes, region: captureRegion, full: isFull})
}

func (h *Hub) saveProfileTransform(fn func(GameProfile) GameProfile) (GameProfile, error) {
	h.profileWrite.Lock()
	defer h.profileWrite.Unlock()
	h.mu.RLock()
	prev := h.profile
	h.mu.RUnlock()

	next := fn(prev)
	next.GameID = prev.GameID
	next = next.Normalize()

	if h.profiles != nil {
		saved, err := h.profiles.Save(next)
		if err != nil {
			return prev, err
		}
		next = saved
	}

	h.mu.Lock()
	h.profile = next
	if prev.FromLang != next.FromLang || prev.ToLang != next.ToLang || prev.TranslatorProvider != next.TranslatorProvider || prev.ModelProfile != next.ModelProfile {
		h.translateRevision++
		if h.latest != nil {
			select {
			case h.translateWake <- struct{}{}:
			default:
			}
		}
	}
	h.mu.Unlock()

	h.broadcast("profile", next)
	return next, nil
}

func (h *Hub) stepSelectedWord(dir int) (HUDUIState, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.latest == nil || h.latest.Analysis == nil {
		return h.hudUILocked(), ""
	}
	tokens := h.latest.Analysis.Tokens
	var indices []int
	for i, tok := range tokens {
		if tok.IsChinese {
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 {
		h.selectedTokenIdx = -1
		return h.hudUILocked(), ""
	}

	pos := -1
	for i, idx := range indices {
		if idx == h.selectedTokenIdx {
			pos = i
			break
		}
	}
	if pos < 0 {
		if dir >= 0 {
			pos = 0
		} else {
			pos = len(indices) - 1
		}
	} else {
		pos = (pos + dir + len(indices)) % len(indices)
	}
	h.selectedTokenIdx = indices[pos]
	h.selectedHanziIdx = 0
	return h.hudUILocked(), tokens[h.selectedTokenIdx].Text
}

func (h *Hub) stepHistory(dir int) (*SubtitleEvent, HUDUIState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.history) == 0 {
		return nil, h.hudUILocked()
	}
	idx := h.historyIdx
	if idx < 0 || idx >= len(h.history) {
		idx = len(h.history) - 1
	} else {
		next := idx + dir
		if next < 0 {
			next = 0
		} else if next >= len(h.history) {
			next = len(h.history) - 1
		}
		idx = next
	}
	h.historyIdx = idx
	ev := h.history[idx]
	h.latest = &ev
	h.selectedTokenIdx = -1
	h.selectedHanziIdx = 0
	return &ev, h.hudUILocked()
}

func (h *Hub) activeSelection() (SubtitleEvent, *dictionary.SegmentToken, int, int, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.latest == nil || h.latest.Analysis == nil {
		return SubtitleEvent{}, nil, 0, -1, fmt.Errorf("%w: nenhuma legenda ativa para minerar", domain.ErrInvalidInput)
	}
	tokens := h.latest.Analysis.Tokens
	var tok *dictionary.SegmentToken
	tokIdx := -1
	if h.selectedTokenIdx >= 0 && h.selectedTokenIdx < len(tokens) && tokens[h.selectedTokenIdx].IsChinese {
		t := tokens[h.selectedTokenIdx]
		tok = &t
		tokIdx = h.selectedTokenIdx
	} else {
		for i := range tokens {
			if tokens[i].IsChinese {
				t := tokens[i]
				tok = &t
				tokIdx = i
				break
			}
		}
	}
	if tok == nil {
		return *h.latest, nil, 0, -1, fmt.Errorf("%w: nenhuma palavra chinesa encontrada na legenda", domain.ErrInvalidInput)
	}
	return *h.latest, tok, h.selectedHanziIdx, tokIdx, nil
}

func blockSentenceForToken(ev *SubtitleEvent, tokIdx int) string {
	if ev == nil {
		return ""
	}
	if tokIdx >= 0 && len(ev.Blocks) > 0 {
		offset := 0
		for _, b := range ev.Blocks {
			if b.Analysis == nil {
				continue
			}
			end := offset + len(b.Analysis.Tokens)
			if tokIdx >= offset && tokIdx < end {
				if s := strings.TrimSpace(b.Text); s != "" {
					return s
				}
				break
			}
			offset = end
		}
	}
	return ev.Text
}

func (h *Hub) mineActiveWord(ctx context.Context) (string, supabase.MineVocabResult, string, error) {
	ev, tok, _, tokIdx, err := h.activeSelection()
	if err != nil {
		return "", supabase.MineVocabResult{}, "", err
	}
	prof := h.Profile()
	simplified := tok.Text
	traditional := simplified
	pinyin := ""
	var meanings []string
	if tok.Word != nil {
		if tok.Word.Simplified != "" {
			simplified = tok.Word.Simplified
		}
		if tok.Word.Traditional != "" {
			traditional = tok.Word.Traditional
		}
		pinyin = tok.Word.Pinyin
		meanings = tok.Word.MeaningsEN
	}
	posCodes := make([]string, 0, len(tok.PoS))
	for _, p := range tok.PoS {
		posCodes = append(posCodes, p.Code)
	}
	res, err := h.store.MineVocab(ctx, h.userID, supabase.MineVocabRequest{
		Simplified:   simplified,
		Traditional:  traditional,
		Pinyin:       pinyin,
		PoSTags:      posCodes,
		MeaningsEN:   meanings,
		SentenceText: blockSentenceForToken(&ev, tokIdx),
		TargetPoS:    strings.Join(posCodes, "、"),
		SourceType:   string(domain.SourceGameOCR),
		SourceTitle:  "Jogo: " + prof.GameID,
	}, h.engine)
	if err != nil {
		return "", res, "", err
	}
	capPath := h.saveCaptureThumbnail(prof.GameID)
	h.afterLocalMining(ctx)
	return simplified, res, capPath, nil
}

func (h *Hub) mineActiveHanzi(ctx context.Context) (string, supabase.MineHanziResult, string, error) {
	ev, tok, hzIdx, tokIdx, err := h.activeSelection()
	if err != nil {
		return "", supabase.MineHanziResult{}, "", err
	}
	if len(tok.Hanzi) == 0 {
		return "", supabase.MineHanziResult{}, "", fmt.Errorf("%w: nenhum Hanzi encontrado na seleção", domain.ErrInvalidInput)
	}
	if hzIdx < 0 || hzIdx >= len(tok.Hanzi) {
		hzIdx = 0
	}
	lit := tok.Hanzi[hzIdx].Literal
	prof := h.Profile()

	var fallback *domain.Hanzi
	if _, hl, _, ok := h.engine.LookupWord(lit, nil); ok && len(hl) > 0 {
		fallback = &domain.Hanzi{
			Literal:        hl[0].Literal,
			Traditional:    hl[0].Traditional,
			PinyinReadings: hl[0].PinyinReadings,
			MeaningsEN:     hl[0].MeaningsEN,
			Radical:        hl[0].Radical,
			StrokeCount:    hl[0].StrokeCount,
			Decomposition:  hl[0].Decomposition,
		}
	}
	res, err := h.store.MineHanzi(ctx, h.userID, supabase.MineHanziRequest{
		Literal:      lit,
		SentenceText: blockSentenceForToken(&ev, tokIdx),
		SourceType:   string(domain.SourceGameOCR),
		SourceTitle:  "Jogo: " + prof.GameID,
	}, fallback)
	if err != nil {
		return "", res, "", err
	}
	capPath := h.saveCaptureThumbnail(prof.GameID)
	h.afterLocalMining(ctx)
	return lit, res, capPath, nil
}

func (h *Hub) resolveSelectedAudio() (string, string) {
	ev, tok, hzIdx, _, err := h.activeSelection()
	if err != nil {
		return "", ""
	}
	if tok.Word != nil && tok.Word.AudioURL != "" {
		return tok.Word.AudioURL, tok.Word.Simplified
	}
	if len(tok.Hanzi) > 0 {
		if hzIdx < 0 || hzIdx >= len(tok.Hanzi) {
			hzIdx = 0
		}
		if tok.Hanzi[hzIdx].AudioURL != "" {
			return tok.Hanzi[hzIdx].AudioURL, tok.Hanzi[hzIdx].Literal
		}
	}
	if tok.Text != "" {
		return "", tok.Text
	}
	return "", ev.Text
}

func (h *Hub) saveCaptureThumbnail(gameID string) string {
	h.mu.RLock()
	saveThumb := h.hudCfg.SaveCaptureThumb
	pngBytes := h.lastCapturePNG
	dir := h.mediaDir
	h.mu.RUnlock()

	if !saveThumb || len(pngBytes) == 0 || strings.TrimSpace(dir) == "" {
		return ""
	}
	capDir := filepath.Join(dir, "captures")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		log.Printf("[hud] aviso ao criar %s: %v", capDir, err)
		return ""
	}
	safeGame := strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(gameID)
	if safeGame == "" {
		safeGame = "game"
	}
	name := fmt.Sprintf("%d_%s.png", time.Now().UTC().UnixMilli(), safeGame)
	fullPath := filepath.Join(capDir, name)
	if err := os.WriteFile(fullPath, pngBytes, 0o644); err != nil {
		log.Printf("[hud] aviso ao salvar captura %s: %v", fullPath, err)
		return ""
	}
	return fullPath
}

// Routes registers the overlay HTML/JS assets, /control companion panel, SSE stream, OCR triggers, and offline mining APIs.
func (h *Hub) Routes() http.Handler {
	mux := http.NewServeMux()

	sub, err := fs.Sub(uiFS, "ui")
	if err == nil {
		fsHandler := http.FileServerFS(sub)
		mux.HandleFunc("GET /overlay", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/overlay/", http.StatusMovedPermanently)
		})
		mux.Handle("GET /overlay/", http.StripPrefix("/overlay/", withOverlayMime(fsHandler)))
		mux.HandleFunc("GET /control", func(w http.ResponseWriter, r *http.Request) {
			data, rerr := uiFS.ReadFile("ui/control.html")
			if rerr != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		})
	}

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/overlay/", http.StatusFound)
	})
	mux.HandleFunc("GET /api/events", h.handleEvents)
	mux.HandleFunc("GET /api/state", h.handleState)
	mux.HandleFunc("GET /api/config", h.handleGetConfig)
	mux.HandleFunc("POST /api/config", h.handleUpdateConfig)
	mux.HandleFunc("GET /api/profiles", h.handleListProfiles)
	mux.HandleFunc("POST /api/profile", h.handleUpdateProfile)
	mux.HandleFunc("GET /api/history", h.handleHistory)
	mux.HandleFunc("POST /api/action", h.handleAction)
	mux.HandleFunc("POST /api/ui-state", h.handleUIStatePatch)
	mux.HandleFunc("POST /api/capture", h.handleCaptureNow)
	mux.HandleFunc("POST /api/capture-full", h.handleCaptureFullNow)
	mux.HandleFunc("POST /api/select-region", h.handleSelectRegion)
	mux.HandleFunc("POST /api/subtitle", h.handlePostSubtitle)
	mux.HandleFunc("POST /api/analyze", h.handleAnalyze)
	mux.HandleFunc("POST /api/translate", h.handleTranslate)
	mux.HandleFunc("GET /api/hanzi/{char}", h.handleHanziDetail)
	mux.HandleFunc("GET /api/examples", h.handleExamples)
	mux.HandleFunc("POST /api/mine-hanzi", h.handleMineHanzi)
	mux.HandleFunc("POST /api/mine-vocab", h.handleMineVocab)
	mux.HandleFunc("GET /media/{path...}", h.handleMedia)
	mux.HandleFunc("POST /api/quit", h.handleQuit)

	return mux
}

func withOverlayMime(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		} else if strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (h *Hub) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.buildStateSnapshot(r.Context()))
}

func (h *Hub) buildStateSnapshot(ctx context.Context) StateSnapshot {
	h.mu.RLock()
	prof := h.profile
	cfg := h.hudCfg.Normalize()
	ui := h.hudUILocked()
	sub := h.latest
	h.mu.RUnlock()

	var providers []translator.ProviderStatus
	if h.tr != nil {
		providers = h.tr.Status(ctx)
	}
	var ocrOK bool
	var ocrMsg string
	if h.ocr != nil {
		ocrOK, ocrMsg = h.ocr.Health(ctx)
	}
	pend, err := h.store.PendingSyncCount(ctx)
	if err != nil {
		log.Printf("[hud] PendingSyncCount aviso: %v", err)
	}

	return StateSnapshot{
		Profile:       prof,
		Config:        cfg,
		HUDUI:         ui,
		Actions:       OrderedActionSpecs(),
		Subtitle:      sub,
		Providers:     providers,
		OCRAvailable:  ocrOK,
		OCRMessage:    ocrMsg,
		PendingOutbox: pend,
	}
}

func (h *Hub) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming não suportado", http.StatusInternalServerError)
		return
	}
	// Long-lived SSE streams must not be cut off by http.Server.WriteTimeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan sseMessage, 24)
	h.subMu.Lock()
	h.subscribers[ch] = struct{}{}
	h.subMu.Unlock()
	defer func() {
		h.subMu.Lock()
		delete(h.subscribers, ch)
		h.subMu.Unlock()
	}()

	if b, err := json.Marshal(h.buildStateSnapshot(r.Context())); err == nil {
		_, _ = fmt.Fprintf(w, "event: state\ndata: %s\n\n", b)
		flusher.Flush()
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case msg := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", msg.event, msg.data)
			flusher.Flush()
		}
	}
}

func (h *Hub) broadcast(event string, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	msg := sseMessage{event: event, data: string(b)}
	h.subMu.Lock()
	defer h.subMu.Unlock()
	for ch := range h.subscribers {
		select {
		case ch <- msg:
		default:
			// Drop oldest frame for lagging consumer instead of blocking loop
		}
	}
}

func (h *Hub) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.Config())
}

func (h *Hub) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var patch map[string]json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&patch); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}

	prev := h.Config()
	rawPrev, err := json.Marshal(prev)
	if err != nil {
		writeErr(w, err)
		return
	}
	var merged map[string]any
	if err := json.Unmarshal(rawPrev, &merged); err != nil {
		writeErr(w, err)
		return
	}
	for k, v := range patch {
		var decoded any
		if err := json.Unmarshal(v, &decoded); err == nil {
			merged[k] = decoded
		}
	}
	mergedBytes, err := json.Marshal(merged)
	if err != nil {
		writeErr(w, err)
		return
	}
	var next HUDConfig
	if err := json.Unmarshal(mergedBytes, &next); err != nil {
		writeErr(w, fmt.Errorf("%w: config HUD inválida", domain.ErrInvalidInput))
		return
	}
	next = next.Normalize()

	if h.cfgStore != nil {
		saved, serr := h.cfgStore.Save(next)
		if serr != nil {
			writeErr(w, serr)
			return
		}
		next = saved
	}

	h.mu.Lock()
	h.hudCfg = next
	h.mu.Unlock()

	if h.onConfigChange != nil {
		h.onConfigChange(next)
	}
	h.broadcast("config", next)
	writeJSON(w, http.StatusOK, next)
}

func (h *Hub) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	var list []GameProfile
	if h.profiles != nil {
		list = h.profiles.List()
	}
	if list == nil {
		list = []GameProfile{h.Profile()}
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": list})
}

func (h *Hub) handleHistory(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	items := append([]SubtitleEvent(nil), h.history...)
	idx := h.historyIdx
	h.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"items":         items,
		"history_index": idx,
	})
}

func (h *Hub) handleAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	res, err := h.DispatchAction(r.Context(), req.Action)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Hub) handleUIStatePatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SelectedTokenIdx *int    `json:"selected_token_idx"`
		SelectedHanziIdx *int    `json:"selected_hanzi_idx"`
		Interactive      *bool   `json:"interactive"`
		Visible          *bool   `json:"visible"`
		Monitor          *Region `json:"monitor"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	hasUIPatch := req.SelectedTokenIdx != nil || req.SelectedHanziIdx != nil || req.Interactive != nil || req.Visible != nil
	h.mu.Lock()
	if req.SelectedTokenIdx != nil {
		h.selectedTokenIdx = *req.SelectedTokenIdx
	}
	if req.SelectedHanziIdx != nil {
		h.selectedHanziIdx = *req.SelectedHanziIdx
	}
	if req.Interactive != nil {
		h.interactive = *req.Interactive
	}
	if req.Visible != nil {
		h.visible = *req.Visible
	}
	if req.Monitor != nil && req.Monitor.IsValid() {
		h.monitor = *req.Monitor
	}
	ui := h.hudUILocked()
	h.mu.Unlock()
	if hasUIPatch {
		h.broadcast("hud_ui", ui)
	}
	writeJSON(w, http.StatusOK, ui)
}

func (h *Hub) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	var patch map[string]json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&patch); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}

	next, err := h.saveProfileTransform(func(prev GameProfile) GameProfile {
		rawPrev, err := json.Marshal(prev)
		if err != nil {
			return prev
		}
		var merged map[string]any
		if err := json.Unmarshal(rawPrev, &merged); err != nil {
			return prev
		}
		for k, v := range patch {
			var decoded any
			if err := json.Unmarshal(v, &decoded); err == nil {
				merged[k] = decoded
			}
		}
		mergedBytes, err := json.Marshal(merged)
		if err != nil {
			return prev
		}
		var out GameProfile
		if err := json.Unmarshal(mergedBytes, &out); err != nil {
			return prev
		}
		return out
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, next)
}

func (h *Hub) handleCaptureNow(w http.ResponseWriter, r *http.Request) {
	ev, err := h.captureOnce(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if ev == nil {
		writeJSON(w, http.StatusOK, map[string]any{"empty": true, "message": "Nenhum texto chinês reconhecido na área"})
		return
	}
	writeJSON(w, http.StatusOK, *ev)
}

func (h *Hub) handleCaptureFullNow(w http.ResponseWriter, r *http.Request) {
	ev, err := h.captureFullOnce(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if ev == nil {
		writeJSON(w, http.StatusOK, map[string]any{"empty": true, "message": "Nenhum texto chinês reconhecido na tela"})
		return
	}
	writeJSON(w, http.StatusOK, *ev)
}

func (h *Hub) handleSelectRegion(w http.ResponseWriter, r *http.Request) {
	res, err := h.DispatchAction(r.Context(), "select_region")
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res.Profile)
}

func (h *Hub) handlePostSubtitle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text   string `json:"text"`
		Source string `json:"source"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	ev, err := h.ProcessSubtitle(r.Context(), req.Text, req.Source)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (h *Hub) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text   string `json:"text"`
		Cursor int    `json:"cursor"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	h.mu.RLock()
	known := h.knownSnapshot
	h.mu.RUnlock()
	res := h.engine.Analyze(req.Text, req.Cursor, known)
	writeJSON(w, http.StatusOK, res)
}

func (h *Hub) handleTranslate(w http.ResponseWriter, r *http.Request) {
	if h.tr == nil {
		writeErr(w, fmt.Errorf("%w: tradutor indisponível", domain.ErrInvalidInput))
		return
	}
	var req translator.TranslateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	p := h.Profile()
	if req.FromLang == "" {
		req.FromLang = p.FromLang
	}
	if req.ToLang == "" {
		req.ToLang = p.ToLang
	}
	if req.Provider == "" {
		req.Provider = p.TranslatorProvider
	}
	if req.Model == "" {
		req.Model = p.ModelProfile
	}
	res, err := h.tr.TranslateWithOptions(r.Context(), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Hub) handleHanziDetail(w http.ResponseWriter, r *http.Request) {
	ch := strings.TrimSpace(r.PathValue("char"))
	detail, err := h.store.GetHanziDetail(r.Context(), h.userID, ch)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Hub) handleExamples(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("text"))
	if target == "" {
		writeErr(w, fmt.Errorf("%w: text obrigatório", domain.ErrInvalidInput))
		return
	}
	limit := 2
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v >= 1 && v <= 5 {
		limit = v
	}
	h.mu.RLock()
	known := h.knownSnapshot
	h.mu.RUnlock()

	list, err := h.store.FindIPlusOneSentences(r.Context(), target, known, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	if list == nil {
		list = []supabase.ExampleSentence{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"examples": list})
}

func (h *Hub) handleMineHanzi(w http.ResponseWriter, r *http.Request) {
	var req supabase.MineHanziRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	prof := h.Profile()
	req.SourceType = string(domain.SourceGameOCR)
	if strings.TrimSpace(req.SourceTitle) == "" {
		req.SourceTitle = "Jogo: " + prof.GameID
	}

	var fallback *domain.Hanzi
	if _, hl, _, ok := h.engine.LookupWord(strings.TrimSpace(req.Literal), nil); ok && len(hl) > 0 {
		fallback = &domain.Hanzi{
			Literal:        hl[0].Literal,
			Traditional:    hl[0].Traditional,
			PinyinReadings: hl[0].PinyinReadings,
			MeaningsEN:     hl[0].MeaningsEN,
			Radical:        hl[0].Radical,
			StrokeCount:    hl[0].StrokeCount,
			Decomposition:  hl[0].Decomposition,
		}
	}
	res, err := h.store.MineHanzi(r.Context(), h.userID, req, fallback)
	if err != nil {
		writeErr(w, err)
		return
	}
	_ = h.saveCaptureThumbnail(prof.GameID)
	h.afterLocalMining(r.Context())
	writeJSON(w, http.StatusCreated, res)
}

func (h *Hub) handleMineVocab(w http.ResponseWriter, r *http.Request) {
	var req supabase.MineVocabRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: JSON inválido", domain.ErrInvalidInput))
		return
	}
	prof := h.Profile()
	req.SourceType = string(domain.SourceGameOCR)
	if strings.TrimSpace(req.SourceTitle) == "" {
		req.SourceTitle = "Jogo: " + prof.GameID
	}
	res, err := h.store.MineVocab(r.Context(), h.userID, req, h.engine)
	if err != nil {
		writeErr(w, err)
		return
	}
	_ = h.saveCaptureThumbnail(prof.GameID)
	h.afterLocalMining(r.Context())
	writeJSON(w, http.StatusCreated, res)
}

func (h *Hub) afterLocalMining(ctx context.Context) {
	if err := h.refreshKnownSnapshot(ctx); err != nil {
		log.Printf("[hud] falha ao atualizar knownSnapshot local: %v", err)
		return
	}
	h.mu.Lock()
	var updated *SubtitleEvent
	if h.latest != nil {
		an := h.engine.Analyze(h.latest.Text, 0, h.knownSnapshot)
		copyEv := *h.latest
		copyEv.Analysis = &an
		h.seq++
		copyEv.Seq = h.seq
		h.latest = &copyEv
		updated = &copyEv
	}
	h.mu.Unlock()
	if updated != nil {
		h.broadcast("subtitle", *updated)
	}
	if pend, err := h.store.PendingSyncCount(ctx); err == nil {
		h.broadcast("outbox", map[string]int{"pending_outbox": pend})
	}
}

func (h *Hub) refreshKnownSnapshot(ctx context.Context) error {
	snap, err := h.store.LoadUserKnownSnapshot(ctx, h.userID)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.knownSnapshot = snap
	h.mu.Unlock()
	return nil
}

func (h *Hub) handleMedia(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsRune(rel, '\\') || strings.Contains(r.URL.RawPath, "..") {
		http.NotFound(w, r)
		return
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) || h.mediaDir == "" {
		http.NotFound(w, r)
		return
	}
	absDir, err := filepath.Abs(h.mediaDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	absTarget, err := filepath.Abs(filepath.Join(absDir, cleanRel))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	relCheck, err := filepath.Rel(absDir, absTarget)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		http.NotFound(w, r)
		return
	}
	st, err := os.Stat(absTarget)
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(strings.ToLower(absTarget), ".mp3") {
		w.Header().Set("Content-Type", "audio/mpeg")
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, absTarget)
}

func (h *Hub) handleQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"quitting": true})
	if h.onQuit != nil {
		h.onQuit()
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[hud] writeJSON warning: %v", err)
	}
}

func writeErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		status = http.StatusBadRequest
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
