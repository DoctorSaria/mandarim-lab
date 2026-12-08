package dictionary

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	CedictURL                = "https://www.mdbg.net/chinese/export/cedict/cedict_1_0_ts_utf-8_mdbg.txt.gz"
	MakeMeAHanziDictURL      = "https://raw.githubusercontent.com/skishore/makemeahanzi/master/dictionary.txt"
	MakeMeAHanziGraphicsURL  = "https://raw.githubusercontent.com/skishore/makemeahanzi/master/graphics.txt"
	CedictFilename           = "cedict_ts.u8"
	MakeMeAHanziDictFilename = "dictionary.txt"
	MakeMeAHanziGraphicsFile = "graphics.txt"
)

// DownloadDatasets ensures CC-CEDICT and Make Me a Hanzi files exist in rawDir.
func DownloadDatasets(ctx context.Context, rawDir string, force bool) error {
	if err := os.MkdirAll(rawDir, 0o755); err != nil {
		return fmt.Errorf("falha ao criar diretório %s: %w", rawDir, err)
	}

	client := &http.Client{Timeout: 3 * time.Minute}

	targets := []struct {
		name   string
		url    string
		dest   string
		isGzip bool
	}{
		{
			name:   "CC-CEDICT",
			url:    CedictURL,
			dest:   filepath.Join(rawDir, CedictFilename),
			isGzip: true,
		},
		{
			name:   "Make Me a Hanzi (dictionary.txt)",
			url:    MakeMeAHanziDictURL,
			dest:   filepath.Join(rawDir, MakeMeAHanziDictFilename),
			isGzip: false,
		},
		{
			name:   "Make Me a Hanzi (graphics.txt)",
			url:    MakeMeAHanziGraphicsURL,
			dest:   filepath.Join(rawDir, MakeMeAHanziGraphicsFile),
			isGzip: false,
		},
	}

	for _, t := range targets {
		if !force {
			if st, err := os.Stat(t.dest); err == nil && st.Size() > 0 {
				fmt.Printf("[download] %s já existe (%d bytes), pulando\n", filepath.Base(t.dest), st.Size())
				continue
			}
		}

		fmt.Printf("[download] Baixando %s...\n", t.name)
		if err := downloadFile(ctx, client, t.url, t.dest, t.isGzip); err != nil {
			return fmt.Errorf("falha ao baixar %s: %w", t.name, err)
		}
		if st, err := os.Stat(t.dest); err == nil {
			fmt.Printf("[download] %s salvo (%d bytes)\n", filepath.Base(t.dest), st.Size())
		}
	}

	return nil
}

func downloadFile(ctx context.Context, client *http.Client, url, dest string, isGzip bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("requisição inválida: %w", err)
	}
	req.Header.Set("User-Agent", "mandarim-lab-importer/0.1")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("erro HTTP GET: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status HTTP inesperado %d para %s", resp.StatusCode, url)
	}

	var reader io.Reader = resp.Body
	if isGzip {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return fmt.Errorf("falha ao abrir stream gzip: %w", err)
		}
		defer gz.Close()
		reader = gz
	}

	tmpPath := dest + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("falha ao criar arquivo temporário %s: %w", tmpPath, err)
	}

	if _, err := io.Copy(f, reader); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("falha ao gravar arquivo %s: %w", tmpPath, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("falha ao fechar arquivo %s: %w", tmpPath, err)
	}

	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("falha ao mover arquivo temporário para %s: %w", dest, err)
	}
	return nil
}
