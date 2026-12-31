package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/localdb"
)

func newTestCharAIServer(t *testing.T) (*Server, *localdb.Store, *llm.SecretStore) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	lStore, err := localdb.Open(ctx, filepath.Join(dir, "local.db"))
	if err != nil {
		t.Fatalf("localdb.Open: %v", err)
	}
	t.Cleanup(func() { _ = lStore.Close() })

	secrets, err := llm.OpenSecretStore(filepath.Join(dir, "llm_secrets.json"))
	if err != nil {
		t.Fatalf("llm.OpenSecretStore: %v", err)
	}

	eng := dictionary.NewEngine(nil, nil, nil)
	mock := &mockAPIStore{
		known:    &dictionary.UserKnownSnapshot{Hanzi: map[string]dictionary.CardSummary{}, VocabBySimplified: map[string]dictionary.CardSummary{}},
		settings: domain.DefaultUserSettings("u1"),
	}
	srv := NewServer(eng, mock, "local_single_user", dir, "", "mandarim-audio")
	srv.SetCharAI(lStore, secrets, llm.NewClient(nil))
	return srv, lStore, secrets
}

func TestCharAIConfigAPINeverExposesFullKey(t *testing.T) {
	srv, _, _ := newTestCharAIServer(t)
	handler := withLocalAuth("u1", srv.Routes())

	lvl := 3
	body, _ := json.Marshal(map[string]any{
		"base_url":               "https://api.venice.ai/api/v1",
		"model":                  "zai-org-glm-5",
		"api_key":                "vn-super-secret-token-4321",
		"default_mandarin_level": lvl,
		"default_memory_limit":   24,
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/charai/config", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/charai/config status = %d, body = %s", rec.Code, rec.Body.String())
	}
	raw := rec.Body.String()
	if strings.Contains(raw, "vn-super-secret-token-4321") {
		t.Fatalf("response leaked full API key!")
	}
	if !strings.Contains(raw, "••••4321") {
		t.Fatalf("expected masked hint ••••4321: %s", raw)
	}

	// GET /settings no longer contains Char AI secrets or card.
	sReq := httptest.NewRequest(http.MethodGet, "/settings", nil)
	sRec := httptest.NewRecorder()
	handler.ServeHTTP(sRec, sReq)
	if sRec.Code != http.StatusOK {
		t.Fatalf("GET /settings status = %d", sRec.Code)
	}
	if strings.Contains(sRec.Body.String(), "vn-super-secret-token-4321") || strings.Contains(sRec.Body.String(), "••••4321") {
		t.Fatalf("GET /settings should no longer show Char AI config")
	}

	// Clear key.
	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/config/clear-key", nil)
	cRec := httptest.NewRecorder()
	handler.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusOK {
		t.Fatalf("clear-key status = %d", cRec.Code)
	}
	if strings.Contains(cRec.Body.String(), "••••4321") {
		t.Fatalf("expected key hint gone after clear-key")
	}
}

func TestCharAICRUDPinRewindRegenerateAndModels(t *testing.T) {
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/models" {
			_, _ = fmt.Fprint(w, `{"data":[{"id":"mock-venice"},{"id":"venice-uncensored-1-2"}]}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-venice-7788" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var reqBody map[string]any
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if stream, _ := reqBody["stream"].(bool); !stream {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"model":"mock-venice","choices":[{"message":{"content":"- Resumo: chegaram na delegacia."}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for _, chunk := range []string{
			`data: {"model":"mock-venice","choices":[{"delta":{"content":"你好！"}}]}`,
			`data: {"model":"mock-venice","choices":[{"delta":{"content":"(eu sorrio) Vamos nessa."}}]}`,
			`data: [DONE]`,
		} {
			_, _ = fmt.Fprintf(w, "%s\n\n", chunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer mockLLM.Close()

	srv, lStore, secrets := newTestCharAIServer(t)
	srv.SetCharAI(lStore, secrets, llm.NewClient(mockLLM.Client()))
	if _, err := secrets.SaveProfile(llm.ProfileCharAI, llm.ProfileConfig{
		BaseURL: mockLLM.URL + "/api/v1",
		APIKey:  "test-venice-7788",
		Model:   "mock-venice",
	}); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}
	handler := withLocalAuth("u1", srv.Routes())

	// List models from mock provider.
	mReq := httptest.NewRequest(http.MethodGet, "/api/v1/charai/models", nil)
	mRec := httptest.NewRecorder()
	handler.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK || !strings.Contains(mRec.Body.String(), "venice-uncensored-1-2") {
		t.Fatalf("GET /models unexpected: status=%d body=%s", mRec.Code, mRec.Body.String())
	}

	// Create persona & thread.
	pBody, _ := json.Marshal(map[string]any{
		"user_name":       "Rubuska",
		"name":            "Leon",
		"scenario":        "Raccoon City",
		"characteristics": "Calmo",
		"first_message":   "(eu verifico a lanterna) Pronto?",
		"temperature":     0.85,
	})
	pReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/personas", bytes.NewReader(pBody))
	pRec := httptest.NewRecorder()
	handler.ServeHTTP(pRec, pReq)
	var persona localdb.CharAIPersona
	_ = json.Unmarshal(pRec.Body.Bytes(), &persona)

	tBody, _ := json.Marshal(map[string]any{
		"persona_id":     persona.ID,
		"mandarin_level": 3,
		"memory_limit":   10,
	})
	tReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/threads", bytes.NewReader(tBody))
	tRec := httptest.NewRecorder()
	handler.ServeHTTP(tRec, tReq)
	var thread localdb.CharAIThread
	_ = json.Unmarshal(tRec.Body.Bytes(), &thread)
	if thread.MandarinLevel != 3 || thread.MemoryLimit != 10 {
		t.Fatalf("unexpected thread: %+v", thread)
	}

	// Send chat SSE.
	cBody, _ := json.Marshal(map[string]any{"content": "你好 Leon"})
	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/threads/"+thread.ID+"/chat", bytes.NewReader(cBody))
	cRec := httptest.NewRecorder()
	handler.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusOK || !strings.Contains(cRec.Body.String(), "event: done") {
		t.Fatalf("chat SSE failed: status=%d body=%s", cRec.Code, cRec.Body.String())
	}

	msgs, _ := lStore.ListCharAIMessages(context.Background(), "u1", thread.ID, 50)
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(msgs))
	}
	userMsgID := msgs[1].ID

	// Pin message.
	pinBody, _ := json.Marshal(map[string]any{"is_pinned": true})
	pinReq := httptest.NewRequest(http.MethodPatch, "/api/v1/charai/threads/"+thread.ID+"/messages/"+userMsgID, bytes.NewReader(pinBody))
	pinRec := httptest.NewRecorder()
	handler.ServeHTTP(pinRec, pinReq)
	if pinRec.Code != http.StatusOK || !strings.Contains(pinRec.Body.String(), `"is_pinned":true`) {
		t.Fatalf("pin patch failed: status=%d body=%s", pinRec.Code, pinRec.Body.String())
	}

	// Rewind & edit user message.
	rwBody, _ := json.Marshal(map[string]any{"content": "Olá Leon, mudei de ideia!"})
	rwReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/threads/"+thread.ID+"/messages/"+userMsgID+"/rewind-chat", bytes.NewReader(rwBody))
	rwRec := httptest.NewRecorder()
	handler.ServeHTTP(rwRec, rwReq)
	if rwRec.Code != http.StatusOK || !strings.Contains(rwRec.Body.String(), "event: rewound") || !strings.Contains(rwRec.Body.String(), "event: done") {
		t.Fatalf("rewind SSE failed: status=%d body=%s", rwRec.Code, rwRec.Body.String())
	}

	// Regenerate last assistant message.
	rgReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/threads/"+thread.ID+"/regenerate", nil)
	rgRec := httptest.NewRecorder()
	handler.ServeHTTP(rgRec, rgReq)
	if rgRec.Code != http.StatusOK || !strings.Contains(rgRec.Body.String(), "event: regenerated") || !strings.Contains(rgRec.Body.String(), "event: done") {
		t.Fatalf("regenerate SSE failed: status=%d body=%s", rgRec.Code, rgRec.Body.String())
	}

	// Set scene_context and ensure summarize leaves it untouched while saving memory_summary.
	sceneBody, _ := json.Marshal(map[string]any{"scene_context": "Estamos no saguão."})
	scReq := httptest.NewRequest(http.MethodPatch, "/api/v1/charai/threads/"+thread.ID, bytes.NewReader(sceneBody))
	scRec := httptest.NewRecorder()
	handler.ServeHTTP(scRec, scReq)
	if scRec.Code != http.StatusOK {
		t.Fatalf("PATCH scene_context status=%d body=%s", scRec.Code, scRec.Body.String())
	}

	sumReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/threads/"+thread.ID+"/summarize", nil)
	sumRec := httptest.NewRecorder()
	handler.ServeHTTP(sumRec, sumReq)
	if sumRec.Code != http.StatusOK {
		t.Fatalf("POST summarize status=%d body=%s", sumRec.Code, sumRec.Body.String())
	}
	var sumResp struct {
		Thread localdb.CharAIThread `json:"thread"`
	}
	if err := json.Unmarshal(sumRec.Body.Bytes(), &sumResp); err != nil {
		t.Fatalf("decode summarize resp: %v", err)
	}
	if !strings.Contains(sumResp.Thread.MemorySummary, "chegaram na delegacia") || sumResp.Thread.SceneContext != "Estamos no saguão." || sumResp.Thread.SummarizedMsgCount != 3 {
		t.Fatalf("unexpected summarize thread state: %+v", sumResp.Thread)
	}

	// GET /charai renders HTML with topbar Chat button and charai-app.
	pageReq := httptest.NewRequest(http.MethodGet, "/charai", nil)
	pageRec := httptest.NewRecorder()
	handler.ServeHTTP(pageRec, pageReq)
	if pageRec.Code != http.StatusOK || !strings.Contains(pageRec.Body.String(), "charai-app") || !strings.Contains(pageRec.Body.String(), "charai-memory-modal") {
		t.Fatalf("GET /charai failed: status=%d", pageRec.Code)
	}

	// POST /api/v1/charai/personas/expand works with Venice mock returning JSON (even if non-JSON fallback tested too).
	expandBody := `{"target":"scenario","name":"Mei","scenario":"Cafeteria chuvosa em Xangai"}`
	expReq := httptest.NewRequest(http.MethodPost, "/api/v1/charai/personas/expand", strings.NewReader(expandBody))
	expReq.Header.Set("Content-Type", "application/json")
	expRec := httptest.NewRecorder()
	handler.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/charai/personas/expand failed: status=%d body=%s", expRec.Code, expRec.Body.String())
	}
	var expResp struct {
		Fields map[string]string `json:"fields"`
	}
	if err := json.Unmarshal(expRec.Body.Bytes(), &expResp); err != nil {
		t.Fatalf("decode expand resp: %v", err)
	}
	if strings.TrimSpace(expResp.Fields["scenario"]) == "" {
		t.Fatalf("expected expanded scenario field, got: %+v", expResp.Fields)
	}
}
