package localdb

import (
	"context"
	"errors"
	"testing"

	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func TestSyncWorkerOfflineLifecycle(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, engine, userID := seedTestLocalStore(t)

	// Generate an outbox mutation locally while offline.
	if _, err := st.MineHanzi(ctx, userID, supabase.MineHanziRequest{
		Literal:    "水",
		SourceType: "manual",
	}, nil); err != nil {
		t.Fatalf("MineHanzi: %v", err)
	}
	_ = engine

	worker := NewSyncWorker(ctx, st, "", userID, nil)
	defer worker.Close()

	stInitial := worker.Status(ctx)
	if stInitial.Mode != "local_first" || stInitial.Online || stInitial.State != "offline" {
		t.Fatalf("unexpected initial status: %+v", stInitial)
	}
	if stInitial.Pending < 1 {
		t.Fatalf("expected pending >= 1, got %d", stInitial.Pending)
	}

	if err := worker.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow offline returned error: %v", err)
	}
	stAfter := worker.Status(ctx)
	if stAfter.Online || stAfter.State != "offline" || stAfter.Pending < 1 {
		t.Fatalf("unexpected status after offline SyncNow: %+v", stAfter)
	}

	// Verify background loop reacts to Trigger and shuts down cleanly on cancel under -race.
	worker.Start()
	worker.Start()
	worker.Trigger()
	worker.Close()
	if err := worker.SyncNow(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed worker sync = %v, want context.Canceled", err)
	}
}
