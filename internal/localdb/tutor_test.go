package localdb

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/rubuska/mandarim-lab/internal/supabase"
)

func TestTutorStoreCRUDAndPCFirstPull(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "tutor.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	userID := "00000000-0000-4000-8000-000000000001"

	// Save desktop config.
	cfg, err := st.SaveTutorConfig(ctx, userID, supabase.TutorConfigRecord{
		APIKey:                  "AIza-desktop-key",
		Model:                   "gemini-3.5-flash-lite",
		ResponseMode:            "concise",
		PinyinMode:              "smart",
		UseSRSContext:           true,
		AllowExampleSuggestions: true,
	})
	if err != nil {
		t.Fatalf("SaveTutorConfig: %v", err)
	}
	if cfg.SourceDevice != "desktop" {
		t.Fatalf("expected source_device=desktop, got %q", cfg.SourceDevice)
	}

	// Create desktop thread and message.
	th, err := st.CreateTutorThread(ctx, userID, supabase.TutorThread{
		Kind:           "context",
		AnchorSentence: "我就去。",
		AnchorWord:     "就",
		SourceLabel:    "Leitor i+1",
		ResponseMode:   "concise",
		PinyinMode:     "smart",
		UseSRSContext:  true,
	})
	if err != nil {
		t.Fatalf("CreateTutorThread: %v", err)
	}
	m1, err := st.AppendTutorMessage(ctx, userID, th.ID, "user", "role_in_sentence", "Qual o papel de 就?", "", "{}")
	if err != nil {
		t.Fatalf("AppendTutorMessage: %v", err)
	}

	// Save an approved AI example.
	ex, err := st.SaveUserWordExample(ctx, userID, supabase.UserWordExample{
		TargetWord:    "就",
		ChineseText:   "我马上就到。",
		PinyinText:    "Wǒ mǎshàng jiù dào.",
		TranslationPT: "Chego já já.",
		Source:        "tutor_ai",
		ThreadID:      &th.ID,
	})
	if err != nil {
		t.Fatalf("SaveUserWordExample: %v", err)
	}
	listEx, err := st.ListUserWordExamples(ctx, userID, "就")
	if err != nil || len(listEx) != 1 || listEx[0].ID != ex.ID {
		t.Fatalf("unexpected examples: %+v err=%v", listEx, err)
	}

	// Pull remote state where:
	// 1. Mobile tries to overwrite desktop config -> MUST BE IGNORED (PC-first).
	// 2. Mobile tries to overwrite desktop thread title -> MUST BE IGNORED (PC-first).
	// 3. Mobile APPENDS a new message (new UUID) to the active desktop thread -> MUST BE ACCEPTED!
	// 4. Mobile tries to overwrite m1 -> MUST BE IGNORED (PC-first).
	future := time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339Nano)
	newMobileMsgID := "00000000-0000-4000-8000-000000000099"
	err = st.pullTutorState(ctx, userID, supabase.TutorSyncPayload{
		Config: &supabase.TutorConfigRecord{
			BaseURL:      "https://generativelanguage.googleapis.com",
			APIKey:       "AIza-mobile-override",
			Model:        "gemini-4-hydrogen",
			ResponseMode: "detailed",
			PinyinMode:   "all",
			SourceDevice: "mobile",
			UpdatedAt:    future,
		},
		Threads: []supabase.TutorThread{
			{
				ID:            th.ID,
				Kind:          "context",
				Title:         "Título vindo do celular",
				ResponseMode:  "detailed",
				PinyinMode:    "all",
				UseSRSContext: true,
				SourceDevice:  "mobile",
				CreatedAt:     th.CreatedAt,
				UpdatedAt:     future,
			},
		},
		Messages: []supabase.TutorMessage{
			{
				ID:           m1.ID,
				ThreadID:     th.ID,
				Role:         "user",
				Lens:         "free_question",
				Content:      "tentativa de sobrescrever PC",
				MetaJSON:     json.RawMessage("{}"),
				SourceDevice: "mobile",
				CreatedAt:    m1.CreatedAt,
				UpdatedAt:    future,
			},
			{
				ID:           newMobileMsgID,
				ThreadID:     th.ID,
				Role:         "user",
				Lens:         "free_question",
				Content:      "Pergunta extra do celular",
				MetaJSON:     json.RawMessage("{}"),
				SourceDevice: "mobile",
				CreatedAt:    future,
				UpdatedAt:    future,
			},
		},
	})
	if err != nil {
		t.Fatalf("pullTutorState: %v", err)
	}

	gotCfg, ok, _ := st.GetTutorConfig(ctx, userID)
	if !ok || gotCfg.APIKey != "AIza-desktop-key" {
		t.Fatalf("PC-first config violated: %+v", gotCfg)
	}
	gotTh, _ := st.GetTutorThread(ctx, userID, th.ID)
	if gotTh.Title == "Título vindo do celular" {
		t.Fatalf("PC-first thread title violated: %+v", gotTh)
	}
	msgs, _ := st.ListTutorMessages(ctx, userID, th.ID, 50)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages (desktop + mobile append), got %d: %+v", len(msgs), msgs)
	}
	if msgs[0].Content != "Qual o papel de 就?" {
		t.Fatalf("PC-first message edit violated: %+v", msgs[0])
	}
	if msgs[1].ID != newMobileMsgID || msgs[1].Content != "Pergunta extra do celular" {
		t.Fatalf("mobile append missing: %+v", msgs[1])
	}

	// Ensure soft-deleting example marks deleted and hides it.
	if err := st.DeleteUserWordExample(ctx, userID, ex.ID); err != nil {
		t.Fatalf("DeleteUserWordExample: %v", err)
	}
	listEx, _ = st.ListUserWordExamples(ctx, userID, "就")
	if len(listEx) != 0 {
		t.Fatalf("expected 0 examples after delete, got %+v", listEx)
	}

	// Ensure sync_outbox received tutor_sync entries.
	var outboxCnt int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sync_outbox WHERE entity_type = 'tutor_sync'`).Scan(&outboxCnt); err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if outboxCnt == 0 {
		t.Fatal("expected tutor_sync events in sync_outbox")
	}
}
