package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

const defaultTTSEndpoint = "https://translate.google.com/translate_tts"

func (s *Server) handleTTS(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		writeError(w, fmt.Errorf("%w: parâmetro query text é obrigatório", domain.ErrInvalidInput))
		return
	}
	if utf8.RuneCountInString(text) > 180 {
		writeError(w, fmt.Errorf("%w: texto muito longo para TTS (máximo 180 caracteres)", domain.ErrInvalidInput))
		return
	}

	// Layer 1: Exact native .mp3 from local HSK/Anki dataset (< 1ms, 100% offline)
	if localPath, ok := s.resolveExactLocalAudioPath(text); ok {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-MLAB-Audio-Source", "native-mp3")
		http.ServeFile(w, r, localPath)
		return
	}

	// Layer 2: Persistent disk TTS cache (< 1ms)
	cachePath := s.ttsCachePath(text)
	if cachePath != "" {
		if st, err := os.Stat(cachePath); err == nil && !st.IsDir() && st.Size() > 128 {
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			w.Header().Set("X-MLAB-Audio-Source", "tts-cache")
			http.ServeFile(w, r, cachePath)
			return
		}
	}

	// Layer 3: Online zh-CN neural TTS (Mainland Putonghua) with atomic disk caching
	if s.ttsEndpoint != "" {
		if mp3Bytes, ok := s.fetchOnlineTTS(r.Context(), text); ok {
			if cachePath != "" {
				_ = writeFileAtomic(cachePath, mp3Bytes)
			}
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			w.Header().Set("X-MLAB-Audio-Source", "tts-online")
			_, _ = w.Write(mp3Bytes)
			return
		}
	}

	// Layer 4: 100% offline fallback concatenating native local .mp3s of tokens/Hanzi
	if concatBytes, ok := s.synthesizeOfflineMP3(text); ok {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("X-MLAB-Audio-Source", "local-concat")
		_, _ = w.Write(concatBytes)
		return
	}

	http.NotFound(w, r)
}

func (s *Server) resolveExactLocalAudioPath(text string) (string, bool) {
	if s.engine == nil || strings.TrimSpace(s.mediaDir) == "" {
		return "", false
	}
	word, hanzi, _, found := s.engine.LookupWord(text, nil)
	if !found {
		return "", false
	}
	if word != nil && word.AudioURL != "" {
		if p, ok := s.mediaFileForURL(word.AudioURL); ok {
			return p, true
		}
	}
	if len(hanzi) == 1 && hanzi[0].AudioURL != "" {
		if p, ok := s.mediaFileForURL(hanzi[0].AudioURL); ok {
			return p, true
		}
	}
	return "", false
}

func (s *Server) mediaFileForURL(audioURL string) (string, bool) {
	if s.mediaDir == "" || audioURL == "" {
		return "", false
	}
	rel := strings.TrimPrefix(strings.TrimSpace(audioURL), "/media/")
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsRune(rel, '\\') {
		return "", false
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		return "", false
	}
	absMediaDir, err := filepath.Abs(s.mediaDir)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Join(absMediaDir, cleanRel))
	if err != nil {
		return "", false
	}
	relCheck, err := filepath.Rel(absMediaDir, absTarget)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		return "", false
	}
	st, err := os.Stat(absTarget)
	if err != nil || st.IsDir() || st.Size() == 0 {
		return "", false
	}
	return absTarget, true
}

func (s *Server) ttsCachePath(text string) string {
	if strings.TrimSpace(s.mediaDir) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("zh-CN|" + text))
	name := hex.EncodeToString(sum[:])[:24] + ".mp3"
	return filepath.Join(s.mediaDir, "tts", name)
}

func (s *Server) fetchOnlineTTS(ctx context.Context, text string) ([]byte, bool) {
	base := strings.TrimSpace(s.ttsEndpoint)
	if base == "" {
		return nil, false
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, false
	}
	q := u.Query()
	q.Set("ie", "UTF-8")
	q.Set("client", "tw-ob")
	q.Set("tl", "zh-CN")
	q.Set("q", text)
	u.RawQuery = q.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")

	client := s.ttsHTTPClient
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil || len(body) <= 128 {
		return nil, false
	}
	return body, true
}

func (s *Server) synthesizeOfflineMP3(text string) ([]byte, bool) {
	if s.engine == nil || strings.TrimSpace(s.mediaDir) == "" {
		return nil, false
	}
	tokens := s.engine.Segment(text, nil)
	var out bytes.Buffer
	appendFile := func(audioURL string) bool {
		p, ok := s.mediaFileForURL(audioURL)
		if !ok {
			return false
		}
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) == 0 {
			return false
		}
		stripped := stripMP3ID3(raw)
		if len(stripped) == 0 {
			return false
		}
		_, _ = out.Write(stripped)
		return true
	}

	for _, tok := range tokens {
		if !tok.IsChinese {
			continue
		}
		if tok.Word != nil && tok.Word.AudioURL != "" && appendFile(tok.Word.AudioURL) {
			continue
		}
		for _, hl := range tok.Hanzi {
			if hl.AudioURL != "" {
				if appendFile(hl.AudioURL) {
					continue
				}
			}
			// Fallback lookup by literal if token Hanzi lacked AudioURL
			if w, hl2, _, ok := s.engine.LookupWord(hl.Literal, nil); ok {
				if w != nil && w.AudioURL != "" && appendFile(w.AudioURL) {
					continue
				}
				if len(hl2) > 0 && hl2[0].AudioURL != "" {
					appendFile(hl2[0].AudioURL)
				}
			}
		}
	}

	if out.Len() == 0 {
		return nil, false
	}
	return out.Bytes(), true
}

func stripMP3ID3(data []byte) []byte {
	// Strip ID3v2 header if present
	if len(data) >= 10 && string(data[:3]) == "ID3" {
		size := (int(data[6]&0x7f) << 21) |
			(int(data[7]&0x7f) << 14) |
			(int(data[8]&0x7f) << 7) |
			int(data[9]&0x7f)
		offset := 10 + size
		if data[5]&0x10 != 0 {
			offset += 10 // optional ID3v2.4 footer
		}
		if offset > 0 && offset < len(data) {
			data = data[offset:]
		}
	}
	// Strip trailing ID3v1 128-byte tag if present
	if len(data) >= 128 && string(data[len(data)-128:len(data)-125]) == "TAG" {
		data = data[:len(data)-128]
	}
	return data
}

func writeFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "tts-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, target)
}
