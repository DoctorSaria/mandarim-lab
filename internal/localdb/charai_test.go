package localdb

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/domain"
)

var uuidV4Re = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestCharAIStoreLocalOnlyCRUDAndSoftDelete(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	userID := "user-1"

	// Starter persona auto-seeded in the new structured format.
	personas, err := st.ListCharAIPersonas(ctx, userID, "rubuska")
	if err != nil {
		t.Fatalf("ListCharAIPersonas: %v", err)
	}
	if len(personas) != 1 || personas[0].Name != "Mei" || personas[0].UserName != "rubuska" {
		t.Fatalf("unexpected starter persona: %+v", personas)
	}
	if !uuidV4Re.MatchString(personas[0].ID) {
		t.Fatalf("persona ID is not UUID v4: %q", personas[0].ID)
	}
	if _, err := time.Parse(time.RFC3339Nano, personas[0].UpdatedAt); err != nil {
		t.Fatalf("persona updated_at not RFC3339: %q (%v)", personas[0].UpdatedAt, err)
	}

	leon, err := st.SaveCharAIPersona(ctx, userID, CharAIPersona{
		UserName:        "rubuska",
		Name:            "Leon Kennedy",
		Scenario:        "Raccoon City, delegacia escura.",
		Characteristics: "Agente experiente.",
		FirstMessage:    "(eu seguro a lanterna firme) Fique perto de mim.",
		Temperature:     0.9,
	})
	if err != nil {
		t.Fatalf("SaveCharAIPersona: %v", err)
	}

	th1, err := st.CreateCharAIThread(ctx, userID, CharAIThread{
		PersonaID:     leon.ID,
		MandarinLevel: 2,
		MemoryLimit:   12,
		ModelOverride: "venice-uncensored-1-2",
		SceneContext:  "Estamos no saguão principal.",
	})
	if err != nil {
		t.Fatalf("CreateCharAIThread th1: %v", err)
	}
	if th1.MandarinLevel != 2 || th1.MemoryLimit != 12 || th1.ModelOverride != "venice-uncensored-1-2" {
		t.Fatalf("unexpected th1: %+v", th1)
	}

	newLvl := 3
	newMem := 24
	newModel := "zai-org-glm-5"
	newScene := "Agora subimos para o 2º andar."
	newSummary := "Eles chegaram à delegacia e decidiram procurar a chave azul."
	autoSum := true
	sumCount := 12
	th1Upd, err := st.UpdateCharAIThread(ctx, userID, th1.ID, CharAIThreadUpdate{
		MandarinLevel:      &newLvl,
		MemoryLimit:        &newMem,
		ModelOverride:      &newModel,
		SceneContext:       &newScene,
		MemorySummary:      &newSummary,
		AutoSummarize:      &autoSum,
		SummarizedMsgCount: &sumCount,
	})
	if err != nil {
		t.Fatalf("UpdateCharAIThread: %v", err)
	}
	if th1Upd.MandarinLevel != 3 || th1Upd.MemoryLimit != 24 || th1Upd.ModelOverride != newModel || th1Upd.SceneContext != newScene {
		t.Fatalf("unexpected updated thread: %+v", th1Upd)
	}
	if th1Upd.MemorySummary != newSummary || !th1Upd.AutoSummarize || th1Upd.SummarizedMsgCount != 12 {
		t.Fatalf("unexpected updated memory summary fields: %+v", th1Upd)
	}
	// Updating memory_summary alone must leave scene_context untouched.
	newSummary2 := "Resumo atualizado."
	th1Upd2, err := st.UpdateCharAIThread(ctx, userID, th1.ID, CharAIThreadUpdate{MemorySummary: &newSummary2})
	if err != nil || th1Upd2.SceneContext != newScene || th1Upd2.MemorySummary != newSummary2 {
		t.Fatalf("scene_context altered unexpectedly: %+v err=%v", th1Upd2, err)
	}

	m1, err := st.AppendCharAIMessage(ctx, userID, th1.ID, "user", "你好 Leon!", "", "{}")
	if err != nil {
		t.Fatalf("Append m1: %v", err)
	}
	m2, err := st.AppendCharAIMessage(ctx, userID, th1.ID, "assistant", "Oi!", "m", "{}")
	if err != nil {
		t.Fatalf("Append m2: %v", err)
	}
	m3, err := st.AppendCharAIMessage(ctx, userID, th1.ID, "user", "Segunda pergunta", "", "{}")
	if err != nil {
		t.Fatalf("Append m3: %v", err)
	}

	// Pin & in-place edit.
	pinned, err := st.ToggleCharAIMessagePin(ctx, userID, th1.ID, m1.ID, true)
	if err != nil || !pinned.IsPinned {
		t.Fatalf("ToggleCharAIMessagePin failed: %+v err=%v", pinned, err)
	}
	edited, err := st.UpdateCharAIMessageContent(ctx, userID, th1.ID, m2.ID, "Oi, cuidado!")
	if err != nil || edited.Content != "Oi, cuidado!" {
		t.Fatalf("UpdateCharAIMessageContent failed: %+v err=%v", edited, err)
	}

	// Rewind from m1 edits m1 and soft-deletes m2 and m3.
	rewound, delCnt, err := st.RewindAndEditCharAIMessage(ctx, userID, th1.ID, m1.ID, "你好! Tudo pronto?")
	if err != nil {
		t.Fatalf("RewindAndEditCharAIMessage: %v", err)
	}
	if rewound.Content != "你好! Tudo pronto?" || delCnt != 2 {
		t.Fatalf("unexpected rewind result: msg=%+v deleted=%d", rewound, delCnt)
	}
	msgs, _ := st.ListCharAIMessages(ctx, userID, th1.ID, 50)
	if len(msgs) != 2 || msgs[1].ID != m1.ID {
		t.Fatalf("expected [first_message, m1] after rewind, got %+v", msgs)
	}
	_ = m3

	// DeleteLastAssistantMessage skips user message, deletes assistant message.
	deleted, err := st.DeleteLastAssistantMessage(ctx, userID, th1.ID)
	if err != nil || deleted {
		t.Fatalf("expected no delete when last is user, got deleted=%v err=%v", deleted, err)
	}
	if _, err := st.AppendCharAIMessage(ctx, userID, th1.ID, "assistant", "Resposta antiga", "m", "{}"); err != nil {
		t.Fatalf("Append assistant: %v", err)
	}
	deleted, err = st.DeleteLastAssistantMessage(ctx, userID, th1.ID)
	if err != nil || !deleted {
		t.Fatalf("expected last assistant deleted, got deleted=%v err=%v", deleted, err)
	}

	// Soft delete thread and ensure sync_outbox stays completely empty.
	if err := st.DeleteCharAIThread(ctx, userID, th1.ID); err != nil {
		t.Fatalf("DeleteCharAIThread: %v", err)
	}
	if _, err := st.GetCharAIThread(ctx, userID, th1.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after soft delete, got %v", err)
	}
	var outboxCount int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sync_outbox`).Scan(&outboxCount); err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if outboxCount != 0 {
		t.Fatalf("Char AI must not write to sync_outbox, found %d rows", outboxCount)
	}
}
