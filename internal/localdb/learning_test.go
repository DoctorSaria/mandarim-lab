package localdb

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func TestImportLegacyLearningOnce(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy.db")
	const user = "22222222-2222-4222-8222-222222222222"
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.ExecContext(ctx, `
		DELETE FROM sync_meta WHERE key = 'learning_replica';
		INSERT INTO reader_texts VALUES ('legacy-text', ?, 'Texto antigo', '学习', '2026-12-01T10:00:00Z', '2026-12-01T10:00:00Z');
		INSERT INTO game_sentence_progress VALUES (?, 'tat:1', 2, 1, 1, 2, '2026-12-01T10:00:01Z');
	`, user, user)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		store, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		texts, err := store.ListReaderTexts(ctx, user, 20)
		if err != nil || len(texts) != 1 || texts[0].Content != "学习" {
			t.Fatalf("textos importados = %+v, err = %v", texts, err)
		}
		progress, err := store.GetGameProgressSummary(ctx, user)
		if err != nil || progress.TotalXP != 55 {
			t.Fatalf("progresso importado = %+v, err = %v", progress, err)
		}
		pending, err := store.PendingSyncCount(ctx)
		if err != nil || pending != 2 {
			t.Fatalf("outbox depois de reabrir = %d, err = %v", pending, err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// The optional PostgreSQL test expects a disposable database with migrations
// and the fixture user already installed. make test remains offline.
func TestLearningSQLitePostgresRoundTrip(t *testing.T) {
	dbURL := os.Getenv("MLAB_TEST_POSTGRES_URL")
	if dbURL == "" {
		t.Skip("requer PostgreSQL descartável com migrações")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	const user = "22222222-2222-4222-8222-222222222222"
	makeReplica := func(dir string) (*Store, *SyncWorker) {
		t.Helper()
		store, err := Open(ctx, filepath.Join(t.TempDir(), dir))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := store.Close(); err != nil {
				t.Error(err)
			}
		})
		worker := NewSyncWorker(ctx, store, dbURL, user, nil)
		t.Cleanup(worker.Close)
		return store, worker
	}
	desk, syncDesk := makeReplica("desktop.db")
	mobile, syncMobile := makeReplica("device.db")
	doSync := func(worker *SyncWorker) {
		t.Helper()
		if err := worker.SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
		if state := worker.Status(ctx); !state.Online || state.Pending != 0 {
			t.Fatalf("sync incompleto: %+v", state)
		}
	}
	text, err := desk.SaveReaderText(ctx, user, "", "Minha leitura", "我们学习")
	if err != nil {
		t.Fatal(err)
	}
	sentence, err := desk.AddCustomGameSentence(ctx, user, "我们学习", "", "Nós estudamos", "Minha origem")
	if err != nil {
		t.Fatal(err)
	}
	doSync(syncDesk)
	doSync(syncMobile)
	got, err := mobile.GetReaderText(ctx, user, text.ID)
	if err != nil || got.Content != text.Content {
		t.Fatalf("texto sincronizado = %+v, err = %v", got, err)
	}
	items, err := mobile.ListCustomGameSentences(ctx, user, 20)
	if err != nil || len(items) != 1 || items[0].ID != sentence.ID {
		t.Fatalf("frases sincronizadas = %+v, err = %v", items, err)
	}
	for _, attempt := range []struct {
		replica   *Store
		challenge string
		correct   bool
	}{{desk, "typing", true}, {mobile, "assemble", true}, {mobile, "cloze", false}} {
		if _, err := attempt.replica.RecordGameSentenceResult(ctx, user, "custom:"+sentence.ID, attempt.challenge, attempt.correct); err != nil {
			t.Fatal(err)
		}
	}
	if err := mobile.DeleteCustomGameSentence(ctx, user, sentence.ID); err != nil {
		t.Fatal(err)
	}
	if err := mobile.DeleteReaderText(ctx, user, text.ID); err != nil {
		t.Fatal(err)
	}
	doSync(syncDesk)
	doSync(syncMobile)
	doSync(syncDesk)
	doSync(syncDesk)
	p, err := desk.GetGameProgressSummary(ctx, user)
	if err != nil || p.TotalXP != 80 || p.MasteredCount != 1 || p.CustomCount != 0 {
		t.Fatalf("progresso combinado = %+v, err = %v", p, err)
	}
	texts, err := desk.ListReaderTexts(ctx, user, 20)
	if err != nil || len(texts) != 0 {
		t.Fatalf("exclusão do texto = %+v, err = %v", texts, err)
	}
	pool, err := supabase.OpenPool(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := supabase.RecordGameAttempt(ctx, pool, user, "tat:9", "cloze", true); err != nil {
		t.Fatal(err)
	}
	if err := supabase.RecordGameAttempt(ctx, pool, user, "tat:9", "assemble", false); err != nil {
		t.Fatal(err)
	}
	doSync(syncDesk)
	p, err = desk.GetGameProgressSummary(ctx, user)
	if err != nil || p.TotalXP != 135 || p.MasteredCount != 2 {
		t.Fatalf("tentativas do modo PostgreSQL = %+v, err = %v", p, err)
	}
}
