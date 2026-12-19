// Package translator implements pluggable translation routing (local CTranslate2 sidecar + future cloud/mobile APIs).
package translator

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

const (
	ProviderLocalCT2 = "local_ct2"
	ProviderCloudAPI = "cloud_api"
	ProviderOff      = "off"
)

// Config controls translator endpoints, model defaults, timeouts, and in-memory cache size.
type Config struct {
	DefaultProvider string
	LocalURL        string
	CloudEndpoint   string
	CloudAPIKey     string
	CloudModel      string
	Timeout         time.Duration
	CacheSize       int
}

// ConfigFromEnv constructs a translator Config using environment variables and sensible local defaults.
func ConfigFromEnv() Config {
	timeout := 8 * time.Second
	if raw := strings.TrimSpace(os.Getenv("TRANSLATOR_TIMEOUT_MS")); raw != "" {
		if ms, err := strconv.Atoi(raw); err == nil && ms >= 500 && ms <= 60000 {
			timeout = time.Duration(ms) * time.Millisecond
		}
	}
	cacheSize := 512
	if raw := strings.TrimSpace(os.Getenv("TRANSLATOR_CACHE_SIZE")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 10000 {
			cacheSize = n
		}
	}
	prov := NormalizeProvider(os.Getenv("TRANSLATOR_PROVIDER"))
	if prov == "" {
		prov = ProviderLocalCT2
	}
	return Config{
		DefaultProvider: prov,
		LocalURL:        strings.TrimRight(envOrDefault("TRANSLATOR_LOCAL_URL", "http://127.0.0.1:18766"), "/"),
		CloudEndpoint:   strings.TrimSpace(os.Getenv("TRANSLATOR_CLOUD_ENDPOINT")),
		CloudAPIKey:     strings.TrimSpace(os.Getenv("TRANSLATOR_CLOUD_API_KEY")),
		CloudModel:      envOrDefault("TRANSLATOR_CLOUD_MODEL", "gpt-4o-mini"),
		Timeout:         timeout,
		CacheSize:       cacheSize,
	}
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// ProviderStatus reports runtime availability for one translation backend.
type ProviderStatus struct {
	Name       string   `json:"name"`
	Available  bool     `json:"available"`
	Model      string   `json:"model,omitempty"`
	Device     string   `json:"device,omitempty"`
	Directions []string `json:"directions,omitempty"`
	Message    string   `json:"message,omitempty"`
}

// TranslateRequest allows specifying an explicit provider/model override on top of domain.Translator.
type TranslateRequest struct {
	Text     string `json:"text"`
	FromLang string `json:"from_lang"`
	ToLang   string `json:"to_lang"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// NormalizeLang normalizes ISO language tags supported by Mandarim Lab ("zh", "en", "pt").
func NormalizeLang(raw, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return fallback
	case s == "zh" || strings.HasPrefix(s, "zh-") || s == "zh_cn" || s == "cmn":
		return "zh"
	case s == "en" || strings.HasPrefix(s, "en-"):
		return "en"
	case s == "pt" || strings.HasPrefix(s, "pt-") || s == "pt_br" || s == "por":
		return "pt"
	default:
		return s
	}
}

// NormalizeProvider validates provider identifiers.
func NormalizeProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ProviderLocalCT2, "ct2", "local":
		return ProviderLocalCT2
	case ProviderCloudAPI, "cloud", "api":
		return ProviderCloudAPI
	case ProviderOff, "none", "disabled":
		return ProviderOff
	default:
		return ""
	}
}

// LocalSidecarClient calls the local Python CTranslate2 + OCR worker HTTP server.
type LocalSidecarClient struct {
	baseURL string
	client  *http.Client
}

// NewLocalSidecarClient builds an HTTP client targeting the local Python worker.
func NewLocalSidecarClient(baseURL string, timeout time.Duration) *LocalSidecarClient {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return &LocalSidecarClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:  &http.Client{Timeout: timeout},
	}
}

// Translate sends text to POST /translate on the local CTranslate2 sidecar.
func (c *LocalSidecarClient) Translate(ctx context.Context, text, fromLang, toLang, model string) (domain.TranslationResult, error) {
	if c == nil || c.baseURL == "" {
		return domain.TranslationResult{}, errors.New("sidecar CTranslate2 local não configurado")
	}
	payload := map[string]string{
		"text":      text,
		"from_lang": fromLang,
		"to_lang":   toLang,
		"model":     model,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("falha ao serializar requisição CTranslate2: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/translate", bytes.NewReader(body))
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("falha ao criar requisição CTranslate2: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("sidecar CTranslate2 indisponível: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("falha ao ler resposta CTranslate2: %w", err)
	}

	var parsed struct {
		TargetText string `json:"target_text"`
		Model      string `json:"model"`
		Device     string `json:"device"`
		Error      string `json:"error"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return domain.TranslationResult{}, fmt.Errorf("resposta CTranslate2 inválida (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 || parsed.Error != "" {
		msg := parsed.Error
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return domain.TranslationResult{}, fmt.Errorf("CTranslate2 erro: %s", msg)
	}

	provLabel := ProviderLocalCT2
	if parsed.Model != "" {
		provLabel = ProviderLocalCT2 + ":" + parsed.Model
	}
	return domain.TranslationResult{
		SourceText: text,
		TargetText: strings.TrimSpace(parsed.TargetText),
		FromLang:   fromLang,
		ToLang:     toLang,
		Provider:   provLabel,
	}, nil
}

// Health checks GET /health on the local CTranslate2 sidecar.
func (c *LocalSidecarClient) Health(ctx context.Context) ProviderStatus {
	st := ProviderStatus{
		Name:       ProviderLocalCT2,
		Directions: []string{"zh->en", "zh->pt", "en->zh", "pt->zh"},
	}
	if c == nil || c.baseURL == "" {
		st.Message = "URL local não configurada"
		return st
	}
	checkCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		st.Message = err.Error()
		return st
	}
	resp, err := c.client.Do(req)
	if err != nil {
		st.Message = "Sidecar offline (rode ./apps/game-translator/setup.sh)"
		return st
	}
	defer resp.Body.Close()

	var body struct {
		OK     bool   `json:"ok"`
		Model  string `json:"translator_model"`
		Device string `json:"device"`
		Msg    string `json:"translator_message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128*1024)).Decode(&body); err != nil {
		st.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return st
	}
	st.Available = resp.StatusCode == http.StatusOK && body.OK
	st.Model = body.Model
	st.Device = body.Device
	st.Message = body.Msg
	return st
}

// CloudTranslator implements OpenAI-compatible HTTP chat translation for future online/mobile usage.
type CloudTranslator struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
}

// NewCloudTranslator builds a pluggable cloud API translator (optional).
func NewCloudTranslator(endpoint, apiKey, model string, timeout time.Duration) *CloudTranslator {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &CloudTranslator{
		endpoint: strings.TrimSpace(endpoint),
		apiKey:   strings.TrimSpace(apiKey),
		model:    strings.TrimSpace(model),
		client:   &http.Client{Timeout: timeout},
	}
}

// IsConfigured reports whether endpoint and API key are populated.
func (c *CloudTranslator) IsConfigured() bool {
	return c != nil && c.endpoint != "" && c.apiKey != ""
}

// Translate translates text using an OpenAI-compatible chat/completions endpoint.
func (c *CloudTranslator) Translate(ctx context.Context, text, fromLang, toLang string) (domain.TranslationResult, error) {
	if !c.IsConfigured() {
		return domain.TranslationResult{}, fmt.Errorf("%w: tradutor online ainda não configurado (defina TRANSLATOR_CLOUD_ENDPOINT e TRANSLATOR_CLOUD_API_KEY)", domain.ErrInvalidInput)
	}
	model := c.model
	if model == "" {
		model = "gpt-4o-mini"
	}
	prompt := fmt.Sprintf("Translate cleanly and naturally from %s to %s without commentary:\n%s", fromLang, toLang, text)
	body, err := json.Marshal(map[string]any{
		"model":       model,
		"temperature": 0.1,
		"messages": []map[string]string{
			{"role": "system", "content": "You are a concise game dialogue translator."},
			{"role": "user", "content": prompt},
		},
	})
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("falha ao serializar requisição cloud: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("falha ao criar requisição cloud: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.client.Do(req)
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("falha ao chamar tradutor cloud: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return domain.TranslationResult{}, fmt.Errorf("falha ao ler resposta cloud: %w", err)
	}
	if resp.StatusCode >= 400 {
		return domain.TranslationResult{}, fmt.Errorf("tradutor cloud HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.TranslationResult{}, fmt.Errorf("resposta JSON cloud inválida: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return domain.TranslationResult{}, errors.New("resposta cloud sem choices")
	}
	return domain.TranslationResult{
		SourceText: text,
		TargetText: strings.TrimSpace(parsed.Choices[0].Message.Content),
		FromLang:   fromLang,
		ToLang:     toLang,
		Provider:   ProviderCloudAPI + ":" + model,
	}, nil
}

// Router routes domain.Translator requests to the active provider with bounded caching.
type Router struct {
	defaultProvider string
	local           *LocalSidecarClient
	cloud           *CloudTranslator

	mu        sync.Mutex
	cacheSize int
	cache     map[translationKey]*list.Element
	order     list.List
	inflight  map[translationKey]*translationCall
	localSlot chan struct{}
}

type translationKey struct {
	provider, model, from, to, text string
}

type cacheEntry struct {
	key    translationKey
	result domain.TranslationResult
}

type translationCall struct {
	done   chan struct{}
	result domain.TranslationResult
	err    error
}

// Both cache hits and callers waiting on this channel see a complete result.
var _ domain.Translator = (*Router)(nil)

// NewRouter constructs a configured Translator Router.
func NewRouter(cfg Config) *Router {
	defProv := NormalizeProvider(cfg.DefaultProvider)
	if defProv == "" {
		defProv = ProviderLocalCT2
	}
	cacheSize := cfg.CacheSize
	if cacheSize < 0 {
		cacheSize = 0
	}
	return &Router{
		defaultProvider: defProv,
		local:           NewLocalSidecarClient(cfg.LocalURL, cfg.Timeout),
		cloud:           NewCloudTranslator(cfg.CloudEndpoint, cfg.CloudAPIKey, cfg.CloudModel, cfg.Timeout),
		cacheSize:       cacheSize,
		cache:           make(map[translationKey]*list.Element, cacheSize),
		inflight:        make(map[translationKey]*translationCall),
		localSlot:       make(chan struct{}, 1),
	}
}

// LocalURL returns the configured local CTranslate2 sidecar base URL.
func (r *Router) LocalURL() string {
	if r == nil || r.local == nil {
		return ""
	}
	return r.local.baseURL
}

// Translate implements domain.Translator using the default provider (defaults to zh -> en).
func (r *Router) Translate(ctx context.Context, text, fromLang, toLang string) (domain.TranslationResult, error) {
	return r.TranslateWithOptions(ctx, TranslateRequest{
		Text:     text,
		FromLang: fromLang,
		ToLang:   toLang,
		Provider: r.defaultProvider,
	})
}

// TranslateWithOptions resolves language directions, checks bounded cache, and routes to local or cloud backends.
func (r *Router) TranslateWithOptions(ctx context.Context, req TranslateRequest) (domain.TranslationResult, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return domain.TranslationResult{}, fmt.Errorf("%w: texto obrigatório para tradução", domain.ErrInvalidInput)
	}
	fromLang := NormalizeLang(req.FromLang, "zh")
	toLang := NormalizeLang(req.ToLang, "en")

	prov := NormalizeProvider(req.Provider)
	if prov == "" {
		prov = r.defaultProvider
	}
	if prov == ProviderOff {
		return domain.TranslationResult{
			SourceText: text,
			TargetText: "",
			FromLang:   fromLang,
			ToLang:     toLang,
			Provider:   ProviderOff,
		}, nil
	}
	if fromLang == toLang {
		return domain.TranslationResult{
			SourceText: text,
			TargetText: text,
			FromLang:   fromLang,
			ToLang:     toLang,
			Provider:   "identity",
		}, nil
	}

	key := translationKey{provider: prov, model: strings.TrimSpace(req.Model), from: fromLang, to: toLang, text: text}
	for {
		if err := ctx.Err(); err != nil {
			return domain.TranslationResult{}, err
		}
		r.mu.Lock()
		if entry := r.cache[key]; entry != nil {
			r.order.MoveToFront(entry)
			result := entry.Value.(cacheEntry).result
			r.mu.Unlock()
			return result, nil
		}
		if call := r.inflight[key]; call != nil {
			r.mu.Unlock()
			select {
			case <-ctx.Done():
				return domain.TranslationResult{}, ctx.Err()
			case <-call.done:
				// The request that started the work may have been canceled
				// while this caller is still waiting for the translation.
				if errors.Is(call.err, context.Canceled) || errors.Is(call.err, context.DeadlineExceeded) {
					continue
				}
				return call.result, call.err
			}
		}
		call := &translationCall{done: make(chan struct{})}
		r.inflight[key] = call
		r.mu.Unlock()

		call.result, call.err = r.translateUncached(ctx, key)

		r.mu.Lock()
		if call.err == nil && call.result.TargetText != "" && r.cacheSize > 0 {
			if r.order.Len() >= r.cacheSize {
				oldest := r.order.Back()
				delete(r.cache, oldest.Value.(cacheEntry).key)
				r.order.Remove(oldest)
			}
			r.cache[key] = r.order.PushFront(cacheEntry{key: key, result: call.result})
		}
		delete(r.inflight, key)
		close(call.done)
		r.mu.Unlock()
		return call.result, call.err
	}
}

func (r *Router) translateUncached(ctx context.Context, key translationKey) (domain.TranslationResult, error) {
	if key.provider == ProviderCloudAPI {
		return r.cloud.Translate(ctx, key.text, key.from, key.to)
	}
	select {
	case <-ctx.Done():
		return domain.TranslationResult{}, ctx.Err()
	case r.localSlot <- struct{}{}:
		defer func() { <-r.localSlot }()
	}
	return r.local.Translate(ctx, key.text, key.from, key.to, key.model)
}

// Status reports status for both local CTranslate2 and optional Cloud API providers.
func (r *Router) Status(ctx context.Context) []ProviderStatus {
	localStatus := r.local.Health(ctx)
	cloudStatus := ProviderStatus{
		Name:       ProviderCloudAPI,
		Available:  r.cloud.IsConfigured(),
		Model:      r.cloud.model,
		Directions: []string{"zh->en", "zh->pt", "en->zh", "pt->zh"},
	}
	if !cloudStatus.Available {
		cloudStatus.Message = "Opcional (espaço reservado para uso online/celular futuro)"
	}
	return []ProviderStatus{localStatus, cloudStatus}
}
