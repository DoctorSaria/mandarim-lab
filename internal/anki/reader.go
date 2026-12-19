package anki

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/klauspost/compress/zstd"
	"modernc.org/sqlite"
)

var (
	registerCollationOnce sync.Once
	registerCollationErr  error
)

func ensureSQLiteCollation() error {
	registerCollationOnce.Do(func() {
		registerCollationErr = sqlite.RegisterCollationUtf8("unicase", func(left, right string) int {
			return strings.Compare(strings.ToLower(left), strings.ToLower(right))
		})
	})
	return registerCollationErr
}

// RawNote represents a single deduplicated lexical note from the canonical Anki notetype.
type RawNote struct {
	NoteID          int64
	GUID            string
	HSKLevel        int16
	HSKLabel        string
	DeckOrder       int32
	Simplified      string
	Traditional     string
	Pinyin          string
	Zhuyin          string
	PoSRaw          string
	PoSTags         []string
	MeaningsEN      []string
	MeaningRawHTML  string
	AudioFilename   string
	AudioStorageKey string
}

// AudioExtractStats reports the outcome of extracting .mp3 audio files from an .apkg archive.
type AudioExtractStats struct {
	TotalManifestEntries int
	TotalMP3             int
	Extracted            int
	SkippedExisting      int
	IgnoredAssets        int
}

// ReadHSKNotes opens a modern Anki v21b .apkg file, decompresses collection.anki21b,
// and reads all canonical HSK notes ordered by level and note ID.
func ReadHSKNotes(ctx context.Context, apkgPath string) ([]RawNote, error) {
	if err := ensureSQLiteCollation(); err != nil {
		return nil, fmt.Errorf("falha ao registrar collation unicase: %w", err)
	}

	zr, err := zip.OpenReader(apkgPath)
	if err != nil {
		return nil, fmt.Errorf("falha ao abrir .apkg %s: %w", apkgPath, err)
	}
	defer zr.Close()

	colFile := findZipFile(zr.File, "collection.anki21b")
	if colFile == nil {
		return nil, fmt.Errorf("collection.anki21b não encontrado dentro de %s", apkgPath)
	}

	rc, err := colFile.Open()
	if err != nil {
		return nil, fmt.Errorf("falha ao abrir collection.anki21b no zip: %w", err)
	}
	dec, err := zstd.NewReader(rc)
	if err != nil {
		_ = rc.Close()
		return nil, fmt.Errorf("falha ao criar decoder zstd para collection.anki21b: %w", err)
	}

	tmpFile, err := os.CreateTemp("", "mandarim-anki-*.sqlite")
	if err != nil {
		dec.Close()
		_ = rc.Close()
		return nil, fmt.Errorf("falha ao criar arquivo temporário SQLite: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := io.Copy(tmpFile, dec); err != nil {
		_ = tmpFile.Close()
		dec.Close()
		_ = rc.Close()
		return nil, fmt.Errorf("falha ao descomprimir collection.anki21b: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		dec.Close()
		_ = rc.Close()
		return nil, fmt.Errorf("falha ao fechar arquivo temporário SQLite: %w", err)
	}
	dec.Close()
	_ = rc.Close()

	db, err := sql.Open("sqlite", tmpPath)
	if err != nil {
		return nil, fmt.Errorf("falha ao abrir SQLite descomprimido: %w", err)
	}
	defer db.Close()

	var canonicalMID int64
	err = db.QueryRowContext(ctx, `SELECT id FROM notetypes WHERE lower(name) LIKE '%meaning%' LIMIT 1`).Scan(&canonicalMID)
	if err != nil {
		// Fallback to most populated notetype
		err = db.QueryRowContext(ctx, `SELECT mid FROM notes GROUP BY mid ORDER BY count(*) DESC LIMIT 1`).Scan(&canonicalMID)
		if err != nil {
			return nil, fmt.Errorf("falha ao identificar notetype canônico no .apkg: %w", err)
		}
	}

	rows, err := db.QueryContext(ctx, `
		SELECT n.id, n.guid, d.name, n.flds
		FROM notes n
		JOIN cards c ON c.nid = n.id
		JOIN decks d ON c.did = d.id
		WHERE n.mid = ?
		ORDER BY n.id ASC
	`, canonicalMID)
	if err != nil {
		return nil, fmt.Errorf("falha ao consultar notas no .apkg: %w", err)
	}
	defer rows.Close()

	orderByLevel := make(map[int16]int32)
	var notes []RawNote

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var noteID int64
		var guid, deckName, fldsRaw string
		if err := rows.Scan(&noteID, &guid, &deckName, &fldsRaw); err != nil {
			return nil, fmt.Errorf("falha ao ler linha de nota: %w", err)
		}

		fields := strings.Split(fldsRaw, "\x1f")
		if len(fields) < 7 {
			return nil, fmt.Errorf("nota %d possui apenas %d campos (esperado >= 7)", noteID, len(fields))
		}

		hskLevel, hskLabel := parseHSKDeck(deckName)
		orderByLevel[hskLevel]++

		simplified := strings.TrimSpace(fields[0])
		traditional := strings.TrimSpace(fields[1])
		pinyin := strings.TrimSpace(fields[2])
		zhuyin := strings.TrimSpace(fields[3])
		posRaw := strings.TrimSpace(fields[4])
		meaningHTML := strings.TrimSpace(fields[5])
		audioFilename := parseSoundTag(fields[6])
		audioKey := ""
		if audioFilename != "" {
			audioKey = "cmn/" + audioFilename
		}

		notes = append(notes, RawNote{
			NoteID:          noteID,
			GUID:            guid,
			HSKLevel:        hskLevel,
			HSKLabel:        hskLabel,
			DeckOrder:       orderByLevel[hskLevel],
			Simplified:      simplified,
			Traditional:     traditional,
			Pinyin:          pinyin,
			Zhuyin:          zhuyin,
			PoSRaw:          posRaw,
			PoSTags:         NormalizePoS(posRaw),
			MeaningsEN:      ExtractMeaningsFromHTML(meaningHTML, pinyin),
			MeaningRawHTML:  meaningHTML,
			AudioFilename:   audioFilename,
			AudioStorageKey: audioKey,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro durante iteração das notas do .apkg: %w", err)
	}

	return notes, nil
}

// ExtractAudio decompresses all .mp3 files from the .apkg into <mediaBaseDir>/cmn/
// skipping files that already exist with the expected byte size.
func ExtractAudio(ctx context.Context, apkgPath, mediaBaseDir string, workers int) (AudioExtractStats, error) {
	var stats AudioExtractStats
	if workers <= 0 {
		workers = min(runtime.GOMAXPROCS(0), 8)
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}

	zr, err := zip.OpenReader(apkgPath)
	if err != nil {
		return stats, fmt.Errorf("falha ao abrir .apkg %s: %w", apkgPath, err)
	}
	defer zr.Close()

	mediaFile := findZipFile(zr.File, "media")
	if mediaFile == nil {
		return stats, fmt.Errorf("manifesto media não encontrado em %s", apkgPath)
	}

	mrc, err := mediaFile.Open()
	if err != nil {
		return stats, fmt.Errorf("falha ao abrir manifesto media: %w", err)
	}
	mediaCompressed, err := io.ReadAll(mrc)
	_ = mrc.Close()
	if err != nil {
		return stats, fmt.Errorf("falha ao ler manifesto media: %w", err)
	}

	entries, err := DecodeMediaManifest(mediaCompressed)
	if err != nil {
		return stats, err
	}
	stats.TotalManifestEntries = len(entries)

	cmnDir := filepath.Join(mediaBaseDir, "cmn")
	if err := os.MkdirAll(cmnDir, 0o755); err != nil {
		return stats, fmt.Errorf("falha ao criar diretório de mídia %s: %w", cmnDir, err)
	}

	zipByName := make(map[string]*zip.File, len(zr.File))
	for _, zf := range zr.File {
		zipByName[zf.Name] = zf
	}

	type extractJob struct {
		destPath string
		file     *zip.File
	}
	workerCtx, cancelWorkers := context.WithCancelCause(ctx)
	defer cancelWorkers(nil)
	workers = min(workers, len(entries))
	jobs := make(chan extractJob, workers)
	var extractedCount atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
			if err != nil {
				cancelWorkers(fmt.Errorf("falha ao inicializar decoder zstd: %w", err))
				return
			}
			defer decoder.Close()
			for job := range jobs {
				if workerCtx.Err() != nil {
					return
				}
				if err := extractAudioFile(workerCtx, decoder, job.file, job.destPath); err != nil {
					cancelWorkers(fmt.Errorf("falha ao extrair áudio %s: %w", filepath.Base(job.destPath), err))
					return
				}
				extractedCount.Add(1)
			}
		})
	}

	destinations := make(map[string]struct{})
producerLoop:
	for idx, entry := range entries {
		if workerCtx.Err() != nil {
			break
		}
		baseName := filepath.Base(entry.Filename)
		if !strings.HasSuffix(strings.ToLower(baseName), ".mp3") {
			stats.IgnoredAssets++
			continue
		}
		stats.TotalMP3++
		destPath := filepath.Join(cmnDir, baseName)
		if _, duplicate := destinations[destPath]; duplicate {
			stats.SkippedExisting++
			continue
		}
		destinations[destPath] = struct{}{}
		if entry.Size > 0 {
			if st, err := os.Stat(destPath); err == nil && st.Size() == entry.Size {
				stats.SkippedExisting++
				continue
			}
		}
		zf, ok := zipByName[strconv.Itoa(idx)]
		if !ok {
			cancelWorkers(fmt.Errorf("membro zip %d (%s) não encontrado no .apkg", idx, baseName))
			break
		}
		select {
		case jobs <- extractJob{destPath: destPath, file: zf}:
		case <-workerCtx.Done():
			break producerLoop
		}
	}
	close(jobs)
	wg.Wait()
	stats.Extracted = int(extractedCount.Load())
	return stats, context.Cause(workerCtx)
}

func extractAudioFile(ctx context.Context, decoder *zstd.Decoder, file *zip.File, dest string) error {
	rc, err := file.Open()
	if err != nil {
		return fmt.Errorf("falha ao abrir membro zip: %w", err)
	}
	compressed, err := io.ReadAll(rc)
	if closeErr := rc.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("falha ao ler membro zip: %w", err)
	}
	plain, err := decoder.DecodeAll(compressed, nil)
	if err != nil {
		return fmt.Errorf("falha ao descomprimir membro zip: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".audio-*.tmp")
	if err != nil {
		return fmt.Errorf("falha ao criar áudio temporário: %w", err)
	}
	defer os.Remove(tmp.Name()) // O rename remove o nome temporário quando tem sucesso.
	_, err = tmp.Write(plain)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("falha ao gravar áudio: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("falha ao ajustar permissões do áudio: %w", err)
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return fmt.Errorf("falha ao finalizar áudio: %w", err)
	}
	return nil
}

func findZipFile(files []*zip.File, name string) *zip.File {
	for _, f := range files {
		if f.Name == name {
			return f
		}
	}
	return nil
}

func parseHSKDeck(deckName string) (int16, string) {
	parts := strings.Split(deckName, "\x1f")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch p {
		case "HSK 1":
			return 1, "HSK 1"
		case "HSK 2":
			return 2, "HSK 2"
		case "HSK 3":
			return 3, "HSK 3"
		case "HSK 4":
			return 4, "HSK 4"
		case "HSK 5":
			return 5, "HSK 5"
		case "HSK 6":
			return 6, "HSK 6"
		case "HSK 7-9":
			return 7, "HSK 7-9"
		}
	}
	return 7, "HSK 7-9"
}

func parseSoundTag(field string) string {
	s := strings.TrimSpace(field)
	if strings.HasPrefix(s, "[sound:") && strings.HasSuffix(s, "]") {
		name := strings.TrimSuffix(strings.TrimPrefix(s, "[sound:"), "]")
		return filepath.Base(strings.TrimSpace(name))
	}
	return ""
}
