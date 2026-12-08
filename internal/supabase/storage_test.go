package supabase

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestSafeAudioStorageKeyCompatibility(t *testing.T) {
	if got := SafeAudioStorageKey("cmn/cmn-abc.mp3"); got != "cmn/cmn-abc.mp3" {
		t.Fatalf("expected ASCII key unchanged, got %q", got)
	}
	cjk := SafeAudioStorageKey("cmn/cmn-一些.mp3")
	if cjk == "cmn/cmn-一些.mp3" || len(cjk) != len("cmn/")+24+len(".mp3") {
		t.Fatalf("expected deterministic 24-hex hashed key, got %q", cjk)
	}
}

func TestAuthenticateAndUploadAudioDirectory(t *testing.T) {
	var authCalls atomic.Int32
	var uploadCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth/v1/token":
			authCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"jwt-test-token"}`))
		case r.Method == http.MethodPost && len(r.URL.Path) > len("/storage/v1/object/"):
			n := uploadCalls.Add(1)
			// Simulate transient 500 on first upload attempt to verify retry
			if n == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"transient"}`))
				return
			}
			body, _ := io.ReadAll(r.Body)
			if len(body) == 0 || r.Header.Get("Authorization") != "Bearer jwt-test-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Key":"ok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	tok, err := AuthenticateUserPassword(ctx, srv.URL, "anon-key", "user@example.com", "secret")
	if err != nil || tok != "jwt-test-token" || authCalls.Load() != 1 {
		t.Fatalf("AuthenticateUserPassword = (%q, %v)", tok, err)
	}

	mediaDir := t.TempDir()
	cmnDir := filepath.Join(mediaDir, "cmn")
	if err := os.MkdirAll(cmnDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmnDir, "cmn-我.mp3"), []byte("MP3DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmnDir, "cmn-你.mp3"), []byte("MP3DATA2"), 0o644); err != nil {
		t.Fatal(err)
	}
	cacheFile := filepath.Join(t.TempDir(), "uploaded.json")

	stats, err := UploadAudioDirectory(ctx, UploadAudioConfig{
		SupabaseURL:   srv.URL,
		Bucket:        "mandarim-audio",
		APIKey:        "anon-key",
		BearerToken:   tok,
		MediaDir:      mediaDir,
		CacheFile:     cacheFile,
		Workers:       2,
		OnlyAudioKeys: map[string]struct{}{"cmn/cmn-我.mp3": {}},
	})
	if err != nil {
		t.Fatalf("UploadAudioDirectory: %v", err)
	}
	if stats.TotalCandidates != 1 || stats.Uploaded != 1 || stats.Failed != 0 {
		t.Fatalf("unexpected upload stats: %+v", stats)
	}

	// Verify cache file persisted hashed key and second run skips it
	rawCache, err := os.ReadFile(cacheFile)
	if err != nil {
		t.Fatal(err)
	}
	var cachedKeys []string
	if err := json.Unmarshal(rawCache, &cachedKeys); err != nil || len(cachedKeys) != 1 || cachedKeys[0] != SafeAudioStorageKey("cmn/cmn-我.mp3") {
		t.Fatalf("unexpected cache contents: %s", string(rawCache))
	}

	stats2, err := UploadAudioDirectory(ctx, UploadAudioConfig{
		SupabaseURL:   srv.URL,
		Bucket:        "mandarim-audio",
		APIKey:        "anon-key",
		BearerToken:   tok,
		MediaDir:      mediaDir,
		CacheFile:     cacheFile,
		Workers:       2,
		OnlyAudioKeys: map[string]struct{}{"cmn/cmn-我.mp3": {}},
	})
	if err != nil || stats2.SkippedCached != 1 || stats2.Uploaded != 0 {
		t.Fatalf("expected second run to skip cached key, got %+v err=%v", stats2, err)
	}
}
