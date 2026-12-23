package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rubuska/mandarim-lab/internal/dictionary"
	"github.com/rubuska/mandarim-lab/internal/domain"
	"github.com/rubuska/mandarim-lab/internal/llm"
	"github.com/rubuska/mandarim-lab/internal/localdb"
)

func newTestTutorServer(t *testing.T) (*Server, *localdb.Store, *llm.SecretStore) {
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
	srv.SetTutor(lStore)
	return srv, lStore, secrets
}

func TestTutorConfigNeverExposesKeyMirrorsSyncAndIsolatesCharAI(t *testing.T) {
	srv, lStore, _ := newTestTutorServer(t)
	handler := withLocalAuth("u1", srv.Routes())
	ctx := context.Background()

	// Save a Char AI profile first to verify strict isolation.
	charBody, _ := json.Marshal(map[string]any{
		"base_url": "https://api.venice.ai/api/v1",
		"model":    "zai-org-glm-5",
		"api_key":  "vn-char-key-1111",
	})
	charReq := httptest.NewRequest(http.MethodPut, "/api/v1/charai/config", bytes.NewReader(charBody))
	charRec := httptest.NewRecorder()
	handler.ServeHTTP(charRec, charReq)
	if charRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/charai/config status = %d, body = %s", charRec.Code, charRec.Body.String())
	}

	// Save Tutor config (Gemini).
	tutorBody, _ := json.Marshal(map[string]any{
		"base_url":      "https://generativelanguage.googleapis.com",
		"api_key":       "AIza-secret-tutor-9876",
		"model":         "gemini-3.5-flash-lite",
		"response_mode": "concise",
		"pinyin_mode":   "smart",
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/tutor/config", bytes.NewReader(tutorBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/tutor/config status = %d, body = %s", rec.Code, rec.Body.String())
	}
	raw := rec.Body.String()
	if strings.Contains(raw, "AIza-secret-tutor-9876") {
		t.Fatalf("PUT /api/v1/tutor/config leaked full API key!")
	}
	if !strings.Contains(raw, "••••9876") {
		t.Fatalf("expected masked hint ••••9876, got: %s", raw)
	}

	// PC-first sync store must mirror the full key with source_device = "desktop".
	synced, found, err := lStore.GetTutorConfig(ctx, "u1")
	if err != nil {
		t.Fatalf("GetTutorConfig: %v", err)
	}
	if !found {
		t.Fatalf("expected mirrored tutor_config in localdb")
	}
	if synced.APIKey != "AIza-secret-tutor-9876" {
		t.Fatalf("synced APIKey = %q, want AIza-secret-tutor-9876", synced.APIKey)
	}
	if synced.SourceDevice != "desktop" {
		t.Fatalf("synced SourceDevice = %q, want desktop", synced.SourceDevice)
	}

	// Char AI must remain untouched.
	csReq := httptest.NewRequest(http.MethodGet, "/api/v1/charai/status", nil)
	csRec := httptest.NewRecorder()
	handler.ServeHTTP(csRec, csReq)
	if csRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/charai/status status = %d", csRec.Code)
	}
	if !strings.Contains(csRec.Body.String(), "••••1111") {
		t.Fatalf("expected char_ai key hint ••••1111 intact, got: %s", csRec.Body.String())
	}
	if strings.Contains(csRec.Body.String(), "9876") {
		t.Fatalf("char_ai status must not leak tutor key info: %s", csRec.Body.String())
	}

	// GET /tutor must render without leaking the full key.
	pReq := httptest.NewRequest(http.MethodGet, "/tutor", nil)
	pRec := httptest.NewRecorder()
	handler.ServeHTTP(pRec, pReq)
	if pRec.Code != http.StatusOK {
		t.Fatalf("GET /tutor status = %d, body = %s", pRec.Code, pRec.Body.String())
	}
	if strings.Contains(pRec.Body.String(), "AIza-secret-tutor-9876") {
		t.Fatalf("GET /tutor leaked full API key!")
	}

	// Clear key must clear both masked status and synced tutor_config.
	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/tutor/config/clear-key", nil)
	cRec := httptest.NewRecorder()
	handler.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusOK {
		t.Fatalf("clear-key status = %d, body = %s", cRec.Code, cRec.Body.String())
	}
	if strings.Contains(cRec.Body.String(), "••••9876") {
		t.Fatalf("expected key hint gone after clear-key: %s", cRec.Body.String())
	}
	cleared, found, err := lStore.GetTutorConfig(ctx, "u1")
	if err != nil || !found {
		t.Fatalf("GetTutorConfig after clear: found=%v err=%v", found, err)
	}
	if cleared.APIKey != "" {
		t.Fatalf("expected empty synced APIKey after clear-key, got %q", cleared.APIKey)
	}
}

func TestTutorAnalyzeSSESuggestsWithoutAutoSavingAndApprovedExamplesMerge(t *testing.T) {
	exampleBlock := "Aqui está um exemplo:\n:::example\ntarget: 发展\nzh: 中国经济发展很快。\npinyin: Zhōngguó jīngjì fāzhǎn hěn kuài.\npt: A economia chinesa se desenvolve muito rápido.\n:::"
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mock-key-1234" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		payload, _ := json.Marshal(map[string]any{
			"model": "mock-tutor-model",
			"choices": []map[string]any{
				{"delta": map[string]string{"content": exampleBlock}},
			},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", payload)
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer mockLLM.Close()

	srv, _, _ := newTestTutorServer(t)
	handler := withLocalAuth("u1", srv.Routes())

	cfgBody, _ := json.Marshal(map[string]any{
		"base_url": mockLLM.URL,
		"api_key":  "mock-key-1234",
		"model":    "mock-tutor-model",
	})
	cfgReq := httptest.NewRequest(http.MethodPut, "/api/v1/tutor/config", bytes.NewReader(cfgBody))
	cfgRec := httptest.NewRecorder()
	handler.ServeHTTP(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/tutor/config status = %d, body = %s", cfgRec.Code, cfgRec.Body.String())
	}

	analyzeBody, _ := json.Marshal(map[string]any{
		"sentence": "经济发展",
		"word":     "发展",
		"lens":     "more_examples",
	})
	aReq := httptest.NewRequest(http.MethodPost, "/api/v1/tutor/analyze", bytes.NewReader(analyzeBody))
	aRec := httptest.NewRecorder()
	handler.ServeHTTP(aRec, aReq)
	if aRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/tutor/analyze status = %d, body = %s", aRec.Code, aRec.Body.String())
	}
	if ct := aRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected SSE content-type, got %q", ct)
	}
	sse := aRec.Body.String()
	if !strings.Contains(sse, "event: delta") || !strings.Contains(sse, "event: done") {
		t.Fatalf("expected delta and done SSE events, got: %s", sse)
	}
	if !strings.Contains(sse, "中国经济发展很快。") {
		t.Fatalf("expected suggested example in SSE done payload, got: %s", sse)
	}

	// Examples must NOT be auto-saved before explicit user approval.
	listURL := "/api/v1/tutor/examples?word=" + url.QueryEscape("发展")
	lReq := httptest.NewRequest(http.MethodGet, listURL, nil)
	lRec := httptest.NewRecorder()
	handler.ServeHTTP(lRec, lReq)
	if lRec.Code != http.StatusOK {
		t.Fatalf("GET tutor examples status = %d", lRec.Code)
	}
	var listResp struct {
		Examples []struct {
			ID          string `json:"id"`
			Source      string `json:"source"`
			ChineseText string `json:"chinese_text"`
		} `json:"examples"`
	}
	if err := json.Unmarshal(lRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal examples: %v", err)
	}
	if len(listResp.Examples) != 0 {
		t.Fatalf("expected 0 auto-saved examples, got %d", len(listResp.Examples))
	}

	// Approve and save explicitly.
	saveBody, _ := json.Marshal(map[string]any{
		"target_word":    "发展",
		"chinese_text":   "中国经济发展很快。",
		"pinyin_text":    "Zhōngguó jīngjì fāzhǎn hěn kuài.",
		"translation_pt": "A economia chinesa se desenvolve muito rápido.",
		"source":         "tutor_ai",
	})
	sReq := httptest.NewRequest(http.MethodPost, "/api/v1/tutor/examples", bytes.NewReader(saveBody))
	sRec := httptest.NewRecorder()
	handler.ServeHTTP(sRec, sReq)
	if sRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/tutor/examples status = %d, body = %s", sRec.Code, sRec.Body.String())
	}
	var saved struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(sRec.Body.Bytes(), &saved); err != nil || saved.ID == "" {
		t.Fatalf("expected non-empty id in created example, body=%s err=%v", sRec.Body.String(), err)
	}

	// Verify saved list shows it with source tutor_ai.
	lRec2 := httptest.NewRecorder()
	handler.ServeHTTP(lRec2, httptest.NewRequest(http.MethodGet, listURL, nil))
	listResp.Examples = nil
	if err := json.Unmarshal(lRec2.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal saved examples: %v", err)
	}
	if len(listResp.Examples) != 1 || listResp.Examples[0].Source != "tutor_ai" {
		t.Fatalf("expected 1 tutor_ai example, got %+v", listResp.Examples)
	}

	// Verify /api/v1/examples?text=发展 merges it at the front with example_id and source.
	mReq := httptest.NewRequest(http.MethodGet, "/api/v1/examples?text="+url.QueryEscape("发展"), nil)
	mRec := httptest.NewRecorder()
	handler.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/examples status = %d, body = %s", mRec.Code, mRec.Body.String())
	}
	var mergedResp struct {
		Examples []struct {
			ExampleID   string `json:"example_id"`
			Source      string `json:"source"`
			ChineseText string `json:"chinese_text"`
		} `json:"examples"`
	}
	if err := json.Unmarshal(mRec.Body.Bytes(), &mergedResp); err != nil {
		t.Fatalf("unmarshal merged examples: %v", err)
	}
	if len(mergedResp.Examples) == 0 || mergedResp.Examples[0].Source != "tutor_ai" || mergedResp.Examples[0].ExampleID != saved.ID {
		t.Fatalf("expected merged tutor_ai example first with id %s, got %+v", saved.ID, mergedResp.Examples)
	}

	// Delete example and verify it disappears.
	dReq := httptest.NewRequest(http.MethodDelete, "/api/v1/tutor/examples/"+saved.ID, nil)
	dRec := httptest.NewRecorder()
	handler.ServeHTTP(dRec, dReq)
	if dRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/tutor/examples status = %d, body = %s", dRec.Code, dRec.Body.String())
	}
	lRec3 := httptest.NewRecorder()
	handler.ServeHTTP(lRec3, httptest.NewRequest(http.MethodGet, listURL, nil))
	listResp.Examples = nil
	if err := json.Unmarshal(lRec3.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal after delete: %v", err)
	}
	if len(listResp.Examples) != 0 {
		t.Fatalf("expected 0 examples after delete, got %d", len(listResp.Examples))
	}
}

func TestTutorThreadCRUDAndDelete(t *testing.T) {
	srv, _, _ := newTestTutorServer(t)
	handler := withLocalAuth("u1", srv.Routes())

	createBody, _ := json.Marshal(map[string]any{
		"kind":  "chat",
		"title": "Estudo livre",
	})
	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/tutor/threads", bytes.NewReader(createBody))
	cRec := httptest.NewRecorder()
	handler.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/tutor/threads status = %d, body = %s", cRec.Code, cRec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(cRec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("expected thread id, body=%s err=%v", cRec.Body.String(), err)
	}

	// List includes created thread.
	lRec := httptest.NewRecorder()
	handler.ServeHTTP(lRec, httptest.NewRequest(http.MethodGet, "/api/v1/tutor/threads", nil))
	if lRec.Code != http.StatusOK || !strings.Contains(lRec.Body.String(), created.ID) {
		t.Fatalf("GET /api/v1/tutor/threads did not list %s: status=%d body=%s", created.ID, lRec.Code, lRec.Body.String())
	}

	// PATCH updates title and mode.
	uBody, _ := json.Marshal(map[string]any{
		"title":         "Capitais em mandarim",
		"response_mode": "detailed",
	})
	uRec := httptest.NewRecorder()
	handler.ServeHTTP(uRec, httptest.NewRequest(http.MethodPatch, "/api/v1/tutor/threads/"+created.ID, bytes.NewReader(uBody)))
	if uRec.Code != http.StatusOK {
		t.Fatalf("PATCH thread status = %d, body = %s", uRec.Code, uRec.Body.String())
	}
	if !strings.Contains(uRec.Body.String(), "Capitais em mandarim") || !strings.Contains(uRec.Body.String(), "detailed") {
		t.Fatalf("PATCH thread did not persist changes: %s", uRec.Body.String())
	}

	// DELETE removes thread; subsequent messages fetch returns 404.
	dRec := httptest.NewRecorder()
	handler.ServeHTTP(dRec, httptest.NewRequest(http.MethodDelete, "/api/v1/tutor/threads/"+created.ID, nil))
	if dRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE thread status = %d, body = %s", dRec.Code, dRec.Body.String())
	}
	mRec := httptest.NewRecorder()
	handler.ServeHTTP(mRec, httptest.NewRequest(http.MethodGet, "/api/v1/tutor/threads/"+created.ID+"/messages", nil))
	if mRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for deleted thread messages, got %d body=%s", mRec.Code, mRec.Body.String())
	}
}
