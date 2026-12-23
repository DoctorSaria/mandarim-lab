package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMaskAPIKey(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"spaces", "   ", ""},
		{"short", "ab", "••••"},
		{"exactly4", "1234", "••••"},
		{"normal", "vn_secret_key_abcd", "••••abcd"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MaskAPIKey(tc.in); got != tc.want {
				t.Fatalf("MaskAPIKey(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizePromptMode(t *testing.T) {
	tests := []struct {
		raw  string
		want PromptMode
	}{
		{"", PromptModePTPref},
		{"pt_pref", PromptModePTPref},
		{"ZH_PREF", PromptModeZHPref},
		{"mix_pt_zh", PromptModePTPref},
		{"mix_zh_pt", PromptModePTPref},
		{"invalid", PromptModePTPref},
	}
	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			if got := NormalizePromptMode(tc.raw); got != tc.want {
				t.Fatalf("NormalizePromptMode(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestBuildMessagesWindowAndSystemPrompt(t *testing.T) {
	history := []ChatMessage{
		{Role: "system", Content: "should be ignored"},
		{Role: "user", Content: "m1"},
		{Role: "assistant", Content: "m2"},
		{Role: "user", Content: "m3"},
		{Role: "assistant", Content: "m4"},
		{Role: "user", Content: "m5"},
	}
	got := BuildMessages(PromptModeZHPref, PersonaPromptInput{
		UserName:        "Rubuska",
		CharName:        "Leon",
		Scenario:        "Raccoon City",
		Characteristics: "Corajoso e atento",
		SpeechStyle:     "Direto e calmo",
		Limitations:     "Não usa gírias modernas",
		SceneContext:    "Estamos procurando munição na delegacia",
	}, history, 4)
	if len(got) != 5 {
		t.Fatalf("len = %d, want 5 (1 system + 4 history)", len(got))
	}
	if got[0].Role != "system" {
		t.Fatalf("first role = %q, want system", got[0].Role)
	}
	if !strings.Contains(got[0].Content, "Nv. 4") ||
		!strings.Contains(got[0].Content, "Usuário com quem você conversa: Rubuska") ||
		!strings.Contains(got[0].Content, "Seu nome (personagem): Leon") ||
		!strings.Contains(got[0].Content, "Contexto atual da conversa: Estamos procurando munição na delegacia") ||
		!strings.Contains(got[0].Content, "parênteses (...)") {
		t.Fatalf("system prompt missing expected sections: %q", got[0].Content)
	}
	if got[1].Content != "m2" || got[2].Content != "m3" || got[3].Content != "m4" || got[4].Content != "m5" {
		t.Fatalf("window mismatch: %+v", got[1:])
	}
}

func TestSecretStoreIsolationAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm_secrets.json")
	store, err := OpenSecretStore(path)
	if err != nil {
		t.Fatalf("OpenSecretStore: %v", err)
	}

	st, err := store.SaveProfile(ProfileCharAI, ProfileConfig{
		BaseURL:           "https://api.venice.ai/api/v1/",
		APIKey:            "venice-super-secret-9876",
		Model:             "zai-org-glm-5",
		DefaultPromptMode: PromptModePTPref,
	})
	if err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}
	if !st.Configured || st.KeyHint != "••••9876" {
		t.Fatalf("unexpected masked status: %+v", st)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("file perm = %o, want 0600", perm)
	}

	// Reserved tutor profile must NEVER see char_ai's key or endpoint.
	if _, err := store.GetProfile(ProfileTutor); !errors.Is(err, ErrProfileNotConfigured) {
		t.Fatalf("tutor GetProfile err = %v, want ErrProfileNotConfigured", err)
	}
	tutorSt := store.GetMaskedStatus(ProfileTutor)
	if tutorSt.Configured || tutorSt.KeyHint != "" || strings.Contains(tutorSt.BaseURL, "venice") {
		t.Fatalf("tutor leaked char_ai status: %+v", tutorSt)
	}

	// Blank APIKey preserves existing key.
	st2, err := store.SaveProfile(ProfileCharAI, ProfileConfig{
		Model:             "venice-uncensored-1-2",
		DefaultPromptMode: PromptModeZHPref,
	})
	if err != nil {
		t.Fatalf("SaveProfile preserve: %v", err)
	}
	if !st2.Configured || st2.KeyHint != "••••9876" || st2.Model != "venice-uncensored-1-2" || st2.DefaultPromptMode != PromptModeZHPref {
		t.Fatalf("unexpected status after preserve save: %+v", st2)
	}

	// ClearAPIKey removes the secret while keeping non-secret config.
	cleared, err := store.ClearAPIKey(ProfileCharAI)
	if err != nil {
		t.Fatalf("ClearAPIKey: %v", err)
	}
	if cleared.Configured || cleared.KeyHint != "" {
		t.Fatalf("expected cleared status, got %+v", cleared)
	}
	if _, err := store.GetProfile(ProfileCharAI); !errors.Is(err, ErrProfileNotConfigured) {
		t.Fatalf("GetProfile after clear err = %v, want ErrProfileNotConfigured", err)
	}
}

func TestStreamChatSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/chat/completions" {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key-1234" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`data: {"model":"mock-model","choices":[{"delta":{"content":"你好"}}]}`,
			`data: {"model":"mock-model","choices":[{"delta":{"content":"！Tudo bem?"}}]}`,
			`data: [DONE]`,
		}
		for _, c := range chunks {
			_, _ = fmt.Fprintf(w, "%s\n\n", c)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	cfg := ProfileConfig{
		BaseURL: srv.URL + "/api/v1",
		APIKey:  "test-key-1234",
		Model:   "default-model",
	}

	var gotChunks []string
	res, err := client.StreamChat(context.Background(), cfg, ChatRequest{
		Messages: BuildMessages(PromptModePTPref, PersonaPromptInput{CharName: "Mei", Characteristics: "Simpática"}, []ChatMessage{{Role: "user", Content: "oi"}}, 18),
	}, func(chunk string) error {
		gotChunks = append(gotChunks, chunk)
		return nil
	})
	if err != nil {
		t.Fatalf("StreamChat error: %v", err)
	}
	if res.Content != "你好！Tudo bem?" || res.Model != "mock-model" || len(gotChunks) != 2 {
		t.Fatalf("unexpected result: res=%+v chunks=%v", res, gotChunks)
	}
}

func TestStreamChatErrorAndCancel(t *testing.T) {
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"error":{"message":"bad key secret-9999"}}`)
	}))
	defer errSrv.Close()

	client := NewClient(errSrv.Client())
	_, err := client.StreamChat(context.Background(), ProfileConfig{
		BaseURL: errSrv.URL,
		APIKey:  "secret-9999",
		Model:   "m",
	}, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, nil)
	if err == nil {
		t.Fatal("expected error for HTTP 401")
	}
	if strings.Contains(err.Error(), "secret-9999") {
		t.Fatalf("error leaked API key: %v", err)
	}

	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprint(w, "data: {\"model\":\"m\",\"choices\":[{\"delta\":{\"content\":\"part1\"}}]}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slowSrv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, err := client.StreamChat(ctx, ProfileConfig{
		BaseURL: slowSrv.URL,
		APIKey:  "k",
		Model:   "m",
	}, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, func(chunk string) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res.Content != "part1" {
		t.Fatalf("partial content = %q, want part1", res.Content)
	}
}

func TestBuildMessagesWithPinsAndLevels(t *testing.T) {
	history := []ChatMessage{
		{Role: "user", Content: "pinned old", Pinned: true},
		{Role: "assistant", Content: "m2"},
		{Role: "user", Content: "m3"},
		{Role: "assistant", Content: "m4"},
		{Role: "user", Content: "m5"},
		{Role: "assistant", Content: "m6", Pinned: true},
	}
	got := BuildMessagesWithPins(2, PersonaPromptInput{CharName: "Mei"}, history, 4)
	// System + pinned old + tail(m3, m4, m5, m6 deduplicated) = 6 messages.
	if len(got) != 6 {
		t.Fatalf("len = %d, want 6; got=%+v", len(got), got)
	}
	if !strings.Contains(got[0].Content, "Nv. 2") {
		t.Fatalf("expected Nv. 2 instruction in system prompt: %q", got[0].Content)
	}
	wantOrder := []string{"pinned old", "m3", "m4", "m5", "m6"}
	for i, w := range wantOrder {
		if got[i+1].Content != w {
			t.Fatalf("msg[%d] = %q, want %q", i+1, got[i+1].Content, w)
		}
	}
}

func TestListModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"zai-org-glm-5"},{"id":"venice-uncensored-1-2"},{"id":"zai-org-glm-5"}]}`)
	}))
	defer srv.Close()

	client := NewClient(srv.Client())
	models, err := client.ListModels(context.Background(), ProfileConfig{
		BaseURL: srv.URL + "/api/v1",
		APIKey:  "k-1234",
	})
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 || models[0] != "zai-org-glm-5" || models[1] != "venice-uncensored-1-2" {
		t.Fatalf("unexpected models: %v", models)
	}
}

func TestMemorySummarySeparateFromSceneContextAndBuildSummaryMessages(t *testing.T) {
	got := BuildMessagesWithPins(2, PersonaPromptInput{
		CharName:      "Mei",
		MemorySummary: "Ontem eles foram ao parque e Mei perdeu o guarda-chuva.",
		SceneContext:  "Agora estão na estação de metrô esperando a chuva passar.",
	}, []ChatMessage{{Role: "user", Content: "oi"}}, 18)

	sys := got[0].Content
	if !strings.Contains(sys, "Memória resumida do que já aconteceu antes: Ontem eles foram ao parque e Mei perdeu o guarda-chuva.") {
		t.Fatalf("missing memory summary section: %q", sys)
	}
	if !strings.Contains(sys, "Contexto atual da conversa: Agora estão na estação de metrô esperando a chuva passar.") {
		t.Fatalf("missing scene context section: %q", sys)
	}

	sumMsgs := BuildSummaryMessages("Resumo antigo.", []ChatMessage{
		{Role: "user", Content: "Vamos comprar café?"},
		{Role: "assistant", Content: "(eu sorrio) Claro!"},
	})
	if len(sumMsgs) != 2 || sumMsgs[0].Role != "system" || sumMsgs[1].Role != "user" {
		t.Fatalf("unexpected summary messages: %+v", sumMsgs)
	}
	if !strings.Contains(sumMsgs[1].Content, "Resumo antigo.") ||
		!strings.Contains(sumMsgs[1].Content, "Usuário: Vamos comprar café?") ||
		!strings.Contains(sumMsgs[1].Content, "Personagem: (eu sorrio) Claro!") {
		t.Fatalf("unexpected summary prompt body: %q", sumMsgs[1].Content)
	}
}
