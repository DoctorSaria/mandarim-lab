package supabase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

// UploadAudioConfig controls parallel uploading of .mp3 files to Supabase Storage.
type UploadAudioConfig struct {
	SupabaseURL   string
	Bucket        string
	APIKey        string // Anon/publishable key (or service role key)
	BearerToken   string // Access JWT (from user login or service role key)
	MediaDir      string
	CacheFile     string
	Workers       int
	Force         bool
	OnlyAudioKeys map[string]struct{} // Optional subset of storage keys (e.g. "cmn/cmn-我.mp3")
}

// UploadAudioStats summarizes a Supabase Storage upload batch.
type UploadAudioStats struct {
	TotalCandidates int
	Uploaded        int
	SkippedCached   int
	Failed          int
}

// AuthenticateUserPassword signs into Supabase GoTrue with email/password and returns an access token JWT.
func AuthenticateUserPassword(ctx context.Context, supabaseURL, apiKey, email, password string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(supabaseURL), "/")
	if base == "" || apiKey == "" {
		return "", fmt.Errorf("SUPABASE_URL e SUPABASE_ANON_KEY são obrigatórios")
	}
	if strings.TrimSpace(email) == "" || password == "" {
		return "", fmt.Errorf("e-mail e senha do Supabase Auth são obrigatórios")
	}

	body, err := json.Marshal(map[string]string{
		"email":    strings.TrimSpace(email),
		"password": password,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/auth/v1/token?grant_type=password", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", apiKey)

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("falha ao autenticar no Supabase Auth: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // response body already read below

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if readErr != nil {
		return "", fmt.Errorf("falha ao ler resposta do Supabase Auth: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("login Supabase falhou (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.AccessToken == "" {
		return "", fmt.Errorf("resposta de login Supabase sem access_token")
	}
	return parsed.AccessToken, nil
}

// QueryAudioKeysByHSKMax collects unique audio_storage_key values up to hskMax (1..7).
func QueryAudioKeysByHSKMax(ctx context.Context, pool *pgxpool.Pool, hskMax int) (map[string]struct{}, error) {
	rows, err := pool.Query(ctx, `
		SELECT audio_storage_key
		FROM public.hanzi
		WHERE COALESCE(audio_storage_key, '') <> '' AND hsk_level_min BETWEEN 1 AND $1
		UNION
		SELECT audio_storage_key
		FROM public.vocab_items
		WHERE COALESCE(audio_storage_key, '') <> '' AND hsk_level_min BETWEEN 1 AND $1
	`, hskMax)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar áudios HSK <= %d: %w", hskMax, err)
	}
	defer rows.Close()

	out := make(map[string]struct{}, 4096)
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err == nil && k != "" {
			out[k] = struct{}{}
		}
	}
	return out, rows.Err()
}

// QueryAudioKeysForUserCards collects unique audio_storage_key values for the user's current SRS cards.
func QueryAudioKeysForUserCards(ctx context.Context, pool *pgxpool.Pool, userID string) (map[string]struct{}, error) {
	rows, err := pool.Query(ctx, `
		SELECT COALESCE(h.audio_storage_key, '')
		FROM public.cards c
		JOIN public.hanzi h ON h.literal = c.hanzi_literal
		WHERE c.user_id = $1::uuid AND c.subject_type = 'hanzi' AND COALESCE(h.audio_storage_key, '') <> ''
		UNION
		SELECT COALESCE(v.audio_storage_key, '')
		FROM public.cards c
		JOIN public.vocab_items v ON v.id = c.vocab_id
		WHERE c.user_id = $1::uuid AND c.subject_type = 'vocab' AND COALESCE(v.audio_storage_key, '') <> ''
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("falha ao listar áudios dos cards do usuário: %w", err)
	}
	defer rows.Close()

	out := make(map[string]struct{}, 512)
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err == nil && k != "" {
			out[k] = struct{}{}
		}
	}
	return out, rows.Err()
}

// UploadAudioDirectory uploads matching .mp3 files from MediaDir/cmn/ to Supabase Storage in parallel.
func UploadAudioDirectory(ctx context.Context, cfg UploadAudioConfig) (UploadAudioStats, error) {
	var stats UploadAudioStats
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.SupabaseURL), "/")
	if baseURL == "" || cfg.Bucket == "" || cfg.APIKey == "" || cfg.BearerToken == "" {
		return stats, fmt.Errorf("configuração incompleta para Supabase Storage")
	}
	if cfg.Workers <= 0 || cfg.Workers > 16 {
		cfg.Workers = 6
	}
	if cfg.MediaDir == "" {
		cfg.MediaDir = "data/media"
	}
	if cfg.CacheFile == "" {
		cfg.CacheFile = filepath.Join("data/local", "uploaded_audio.json")
	}

	cmnDir := filepath.Join(cfg.MediaDir, "cmn")
	entries, err := os.ReadDir(cmnDir)
	if err != nil {
		return stats, fmt.Errorf("falha ao ler diretório de áudios %s: %w", cmnDir, err)
	}

	uploadedCache := loadUploadedAudioCache(cfg.CacheFile)

	type job struct {
		storageKey string
		localPath  string
	}
	var jobs []job
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".mp3") {
			continue
		}
		key := "cmn/" + ent.Name()
		if cfg.OnlyAudioKeys != nil {
			if _, ok := cfg.OnlyAudioKeys[key]; !ok {
				continue
			}
		}
		stats.TotalCandidates++
		remoteKey := SafeAudioStorageKey(key)
		if !cfg.Force {
			if uploadedCache[remoteKey] {
				stats.SkippedCached++
				continue
			}
		}
		jobs = append(jobs, job{
			storageKey: remoteKey,
			localPath:  filepath.Join(cmnDir, ent.Name()),
		})
	}

	if len(jobs) == 0 {
		return stats, nil
	}

	var mu sync.Mutex
	jobCh := make(chan job, len(jobs))
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	client := &http.Client{Timeout: 25 * time.Second}
	var firstErr error
	var wg sync.WaitGroup

	for range min(cfg.Workers, len(jobs)) {
		wg.Go(func() {
			for j := range jobCh {
				if ctx.Err() != nil {
					return
				}
				if err := uploadSingleAudioWithRetry(ctx, client, baseURL, cfg.Bucket, cfg.APIKey, cfg.BearerToken, j.storageKey, j.localPath); err != nil {
					mu.Lock()
					stats.Failed++
					if firstErr == nil {
						firstErr = fmt.Errorf("%s: %w", j.storageKey, err)
					}
					mu.Unlock()
					continue
				}
				mu.Lock()
				stats.Uploaded++
				uploadedCache[j.storageKey] = true
				if stats.Uploaded%100 == 0 {
					// The final save retries a failed periodic checkpoint.
					_ = saveUploadedAudioCache(cfg.CacheFile, uploadedCache)
				}
				mu.Unlock()
			}
		})
	}

	wg.Wait()
	saveErr := saveUploadedAudioCache(cfg.CacheFile, uploadedCache)
	if saveErr != nil {
		saveErr = fmt.Errorf("falha ao salvar cache de upload: %w", saveErr)
	}
	return stats, errors.Join(ctx.Err(), firstErr, saveErr)
}

func uploadSingleAudioWithRetry(ctx context.Context, client *http.Client, baseURL, bucket, apiKey, bearer, storageKey, localPath string) error {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return err
	}

	parts := strings.Split(storageKey, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	endpoint := baseURL + "/storage/v1/object/" + url.PathEscape(bucket) + "/" + strings.Join(parts, "/")

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 600 * time.Millisecond):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("apikey", apiKey)
		req.Header.Set("x-upsert", "true")
		req.Header.Set("Content-Type", "audio/mpeg")
		req.Header.Set("Cache-Control", "public, max-age=31536000")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		_ = resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			continue
		}
		return lastErr
	}
	return lastErr
}

func loadUploadedAudioCache(path string) map[string]bool {
	out := make(map[string]bool)
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var keys []string
	if err := json.Unmarshal(raw, &keys); err == nil {
		for _, k := range keys {
			out[k] = true
		}
	}
	return out
}

func saveUploadedAudioCache(path string, cache map[string]bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	keys := make([]string, 0, len(cache))
	for k, ok := range cache {
		if ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	raw, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".uploaded-audio-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // O rename consome o nome temporário em caso de sucesso.
	_, err = file.Write(raw)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// SafeAudioStorageKey delegates to domain.SafeAudioStorageKey so local, Postgres, and Storage stay identical.
func SafeAudioStorageKey(key string) string {
	return domain.SafeAudioStorageKey(key)
}
