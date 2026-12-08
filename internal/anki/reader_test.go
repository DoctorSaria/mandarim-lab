package anki

import (
	"archive/zip"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestReadHSKNotesAndExtractAudio(t *testing.T) {
	if err := ensureSQLiteCollation(); err != nil {
		t.Fatalf("ensureSQLiteCollation failed: %v", err)
	}

	tmpDir := t.TempDir()
	sqlitePath := filepath.Join(tmpDir, "collection.sqlite")

	db, err := sql.Open("sqlite", sqlitePath)
	if err != nil {
		t.Fatalf("sql.Open sqlite failed: %v", err)
	}

	schema := `
		CREATE TABLE notetypes (id INTEGER PRIMARY KEY, name TEXT COLLATE unicase);
		CREATE TABLE decks (id INTEGER PRIMARY KEY, name TEXT COLLATE unicase);
		CREATE TABLE notes (id INTEGER PRIMARY KEY, guid TEXT, mid INTEGER, flds TEXT);
		CREATE TABLE cards (id INTEGER PRIMARY KEY, nid INTEGER, did INTEGER);
	`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		t.Fatalf("create synthetic schema failed: %v", err)
	}

	flds1 := strings.Join([]string{
		"发展",
		"發展",
		"fāzhǎn",
		"ㄈㄚ ㄓㄢˇ",
		"动",
		`<span class="pinYinWrapper">fā zhǎn</span><ul><li>development</li><li>to develop</li></ul>`,
		"[sound:cmn-发展.mp3]",
	}, "\x1f")

	flds2 := strings.Join([]string{
		"和",
		"龢",
		"hé",
		"ㄏㄜˊ",
		"形、（动）",
		`<span class="pinYinWrapper">hé</span><ul><li>harmonious</li></ul><span class="pinYinWrapper">hè</span><ul><li>join singing</li></ul>`,
		"[sound:cmn-和.mp3]",
	}, "\x1f")

	_, err = db.Exec(`
		INSERT INTO notetypes (id, name) VALUES (100, 'Basic - New HSK (2025) - meaning');
		INSERT INTO decks (id, name) VALUES
			(10, 'Root`+"\x1f"+`HSK 3`+"\x1f"+`Meaning'),
			(20, 'Root`+"\x1f"+`HSK 7-9`+"\x1f"+`Meaning');
		INSERT INTO notes (id, guid, mid, flds) VALUES
			(1, 'g1', 100, ?),
			(2, 'g2', 100, ?);
		INSERT INTO cards (id, nid, did) VALUES (1, 1, 10), (2, 2, 20);
	`, flds1, flds2)
	if err != nil {
		_ = db.Close()
		t.Fatalf("insert synthetic rows failed: %v", err)
	}
	_ = db.Close()

	sqliteBytes, err := os.ReadFile(sqlitePath)
	if err != nil {
		t.Fatalf("read synthetic sqlite failed: %v", err)
	}

	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("zstd.NewWriter failed: %v", err)
	}
	defer enc.Close()

	mp3One := []byte("ID3-FAKE-MP3-FAZHAN")
	mp3Two := []byte("ID3-FAKE-MP3-HE")
	manifestRaw := buildMediaProtobuf([]MediaEntry{
		{Filename: "cmn-发展.mp3", Size: int64(len(mp3One))},
		{Filename: "_ignored.png", Size: 4},
		{Filename: "cmn-和.mp3", Size: int64(len(mp3Two))},
	})

	apkgPath := filepath.Join(tmpDir, "synthetic.apkg")
	apkgFile, err := os.Create(apkgPath)
	if err != nil {
		t.Fatalf("create apkg failed: %v", err)
	}
	zw := zip.NewWriter(apkgFile)

	writeZipMember := func(name string, payload []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s failed: %v", name, err)
		}
		if _, err := w.Write(payload); err != nil {
			t.Fatalf("zip write %s failed: %v", name, err)
		}
	}

	writeZipMember("collection.anki21b", enc.EncodeAll(sqliteBytes, nil))
	writeZipMember("media", enc.EncodeAll(manifestRaw, nil))
	writeZipMember("0", enc.EncodeAll(mp3One, nil))
	writeZipMember("1", enc.EncodeAll([]byte("PNG!"), nil))
	writeZipMember("2", enc.EncodeAll(mp3Two, nil))

	if err := zw.Close(); err != nil {
		t.Fatalf("zip close failed: %v", err)
	}
	_ = apkgFile.Close()

	ctx := context.Background()
	notes, err := ReadHSKNotes(ctx, apkgPath)
	if err != nil {
		t.Fatalf("ReadHSKNotes failed: %v", err)
	}
	if len(notes) != 2 {
		t.Fatalf("got %d notes, want 2", len(notes))
	}
	if notes[0].Simplified != "发展" || notes[0].HSKLevel != 3 || notes[0].AudioStorageKey != "cmn/cmn-发展.mp3" {
		t.Fatalf("unexpected note 0: %+v", notes[0])
	}
	if notes[1].Simplified != "和" || notes[1].HSKLevel != 7 || notes[1].HSKLabel != "HSK 7-9" {
		t.Fatalf("unexpected note 1: %+v", notes[1])
	}
	if len(notes[1].MeaningsEN) != 1 || notes[1].MeaningsEN[0] != "harmonious" {
		t.Fatalf("unexpected note 1 meanings: %v", notes[1].MeaningsEN)
	}

	mediaOut := filepath.Join(tmpDir, "media")
	stats1, err := ExtractAudio(ctx, apkgPath, mediaOut, 2)
	if err != nil {
		t.Fatalf("ExtractAudio 1 failed: %v", err)
	}
	if stats1.Extracted != 2 || stats1.IgnoredAssets != 1 || stats1.SkippedExisting != 0 {
		t.Fatalf("unexpected stats1: %+v", stats1)
	}

	gotBytes, err := os.ReadFile(filepath.Join(mediaOut, "cmn", "cmn-发展.mp3"))
	if err != nil || string(gotBytes) != string(mp3One) {
		t.Fatalf("extracted mp3 mismatch: err=%v got=%q", err, gotBytes)
	}

	// Second run must skip existing files of matching size.
	stats2, err := ExtractAudio(ctx, apkgPath, mediaOut, 2)
	if err != nil {
		t.Fatalf("ExtractAudio 2 failed: %v", err)
	}
	if stats2.SkippedExisting != 2 || stats2.Extracted != 0 {
		t.Fatalf("unexpected stats2 (idempotency): %+v", stats2)
	}
}
