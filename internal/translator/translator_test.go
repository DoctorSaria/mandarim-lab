package translator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

func TestRouterLocalAndCache(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":                 true,
				"translator_model":   "opus-mt-zh-en",
				"device":             "cuda",
				"translator_message": "ready",
			})
		case "/translate":
			calls.Add(1)
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"target_text": "Chinese enterprise development is fast.",
				"model":       "opus-mt-zh-en",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	router := NewRouter(Config{
		DefaultProvider: ProviderLocalCT2,
		LocalURL:        srv.URL,
		Timeout:         2 * time.Second,
		CacheSize:       4,
	})

	ctx := context.Background()
	res1, err := router.Translate(ctx, "中国企业发展很快。", "", "")
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if res1.FromLang != "zh" || res1.ToLang != "en" || res1.TargetText != "Chinese enterprise development is fast." {
		t.Fatalf("unexpected translation result: %+v", res1)
	}

	// Second identical call should hit cache and avoid HTTP round-trip.
	res2, err := router.Translate(ctx, "中国企业发展很快。", "zh-CN", "en-US")
	if err != nil {
		t.Fatalf("Translate cached failed: %v", err)
	}
	if res2.TargetText != res1.TargetText || calls.Load() != 1 {
		t.Fatalf("expected cache hit (calls=1), got calls=%d res=%+v", calls.Load(), res2)
	}

	// Concurrent verification under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, gerr := router.Translate(ctx, "中国企业发展很快。", "zh", "en"); gerr != nil {
				t.Errorf("concurrent Translate error: %v", gerr)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("expected 1 total HTTP call after concurrent cache hits, got %d", calls.Load())
	}

	statuses := router.Status(ctx)
	if len(statuses) != 2 || !statuses[0].Available || statuses[0].Device != "cuda" || statuses[1].Available {
		t.Fatalf("unexpected provider statuses: %+v", statuses)
	}
}

func TestRouterProvidersAndErrors(t *testing.T) {
	t.Parallel()

	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "Bom dia"}},
			},
		})
	}))
	defer cloudSrv.Close()

	router := NewRouter(Config{
		DefaultProvider: ProviderLocalCT2,
		CloudEndpoint:   cloudSrv.URL,
		CloudAPIKey:     "sk-test",
		CloudModel:      "test-model",
		Timeout:         2 * time.Second,
		CacheSize:       8,
	})

	ctx := context.Background()

	// Empty text validation
	if _, err := router.Translate(ctx, "   ", "zh", "en"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty text, got %v", err)
	}

	// Off provider returns empty target without error
	offRes, err := router.TranslateWithOptions(ctx, TranslateRequest{
		Text:     "你好",
		FromLang: "zh",
		ToLang:   "en",
		Provider: ProviderOff,
	})
	if err != nil || offRes.Provider != ProviderOff || offRes.TargetText != "" {
		t.Fatalf("unexpected off result: %+v err=%v", offRes, err)
	}

	// Cloud provider works via explicit option
	cloudRes, err := router.TranslateWithOptions(ctx, TranslateRequest{
		Text:     "早安",
		FromLang: "zh",
		ToLang:   "pt-BR",
		Provider: ProviderCloudAPI,
	})
	if err != nil || cloudRes.TargetText != "Bom dia" || cloudRes.ToLang != "pt" {
		t.Fatalf("unexpected cloud result: %+v err=%v", cloudRes, err)
	}

	// Unconfigured cloud returns domain.ErrInvalidInput cleanly
	unconfigured := NewRouter(Config{})
	if _, err := unconfigured.TranslateWithOptions(ctx, TranslateRequest{
		Text:     "你好",
		Provider: ProviderCloudAPI,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when cloud is unconfigured, got %v", err)
	}
}

func TestRouterSharesColdRequests(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-req.Context().Done():
			return
		case <-release:
		}
		if err := json.NewEncoder(w).Encode(map[string]string{"target_text": "Good morning"}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	router := NewRouter(Config{LocalURL: server.URL, CacheSize: 8})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var workers sync.WaitGroup
	start := make(chan struct{})
	for range 12 {
		workers.Go(func() {
			<-start
			result, err := router.Translate(ctx, "早上好", "zh", "en")
			if err != nil || result.TargetText != "Good morning" {
				t.Errorf("translate = %+v, err = %v", result, err)
			}
		})
	}
	close(start)
	select {
	case <-entered:
	case <-ctx.Done():
		close(release)
		workers.Wait()
		t.Fatal("nenhum worker alcançou o tradutor")
	}
	waiterCtx, cancelWaiter := context.WithCancel(ctx)
	cancelWaiter()
	if _, err := router.Translate(waiterCtx, "早上好", "zh", "en"); !errors.Is(err, context.Canceled) {
		t.Errorf("requisição cancelada retornou %v", err)
	}
	close(release)
	workers.Wait()
	if calls.Load() != 1 {
		t.Fatalf("chamadas ao tradutor = %d, esperado 1", calls.Load())
	}
}
