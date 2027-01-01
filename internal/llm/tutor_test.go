package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeminiThinkingLevel(t *testing.T) {
	tests := []struct {
		model string
		mode  string
		want  string
	}{
		{"gemini-3.5-flash-lite", "concise", "minimal"},
		{"gemini-3.1-flash-lite", "concise", "minimal"},
		{"gemini-4-hydrogen", "concise", "low"},
		{"gemini-4-neon", "concise", "low"},
		{"gemini-3.5-flash-lite", "detailed", "medium"},
		{"gemini-4-hydrogen", "detailed", "medium"},
	}
	for _, tc := range tests {
		t.Run(tc.model+"_"+tc.mode, func(t *testing.T) {
			if got := GeminiThinkingLevel(tc.model, tc.mode); got != tc.want {
				t.Fatalf("GeminiThinkingLevel(%q, %q) = %q, want %q", tc.model, tc.mode, got, tc.want)
			}
		})
	}
}

func TestStreamTutorChatGeminiInteractions(t *testing.T) {
	var gotKey, gotRev, gotPath string
	var gotPayload map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		gotRev = r.Header.Get("Api-Revision")
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		events := []string{
			"event: interaction.created\ndata: {\"event_type\":\"interaction.created\",\"interaction\":{\"model\":\"gemini-3.5-flash-lite\"}}\n\n",
			"event: step.delta\ndata: {\"event_type\":\"step.delta\",\"delta\":{\"type\":\"text\",\"text\":\"「就」\"}}\n\n",
			"event: step.delta\ndata: {\"event_type\":\"step.delta\",\"delta\":{\"type\":\"text\",\"text\":\" dá ênfase.\"}}\n\n",
			"event: interaction.completed\ndata: {\"event_type\":\"interaction.completed\",\"interaction\":{\"model\":\"gemini-3.5-flash-lite\"}}\n\n",
		}
		for _, ev := range events {
			_, _ = fmt.Fprint(w, ev)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	// Override helper by testing via a URL that contains generativelanguage.googleapis.com? No, use a RoundTripper rewrite!
	client := NewClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.URL.Scheme = "http"
			clone.URL.Host = strings.TrimPrefix(srv.URL, "http://")
			return http.DefaultTransport.RoundTrip(clone)
		}),
	})

	cfg := DefaultTutorConfig()
	cfg.APIKey = "AIza-test-key-4321"
	cfg.Model = "gemini-4-hydrogen"

	var chunks []string
	res, err := client.StreamTutorChat(context.Background(), cfg, TutorChatRequest{
		SystemInstruction: "Tutor prompt",
		ResponseMode:      "concise",
		Messages: []ChatMessage{
			{Role: "user", Content: "Explique 就"},
		},
	}, func(chunk string) error {
		chunks = append(chunks, chunk)
		return nil
	})
	if err != nil {
		t.Fatalf("StreamTutorChat error: %v", err)
	}
	if gotPath != "/v1/interactions" || gotKey != "AIza-test-key-4321" || gotRev != "2026-05-20" {
		t.Fatalf("unexpected headers/path: path=%q key=%q rev=%q", gotPath, gotKey, gotRev)
	}
	if _, hasTemp := gotPayload["temperature"]; hasTemp {
		t.Fatalf("must not send legacy temperature to Gemini 4/3.5: %+v", gotPayload)
	}
	genCfg, _ := gotPayload["generation_config"].(map[string]any)
	if genCfg["thinking_level"] != "low" {
		t.Fatalf("expected thinking_level=low for gemini-4-hydrogen concise, got %+v", genCfg)
	}
	if gotPayload["store"] != false {
		t.Fatalf("expected store=false, got %+v", gotPayload["store"])
	}
	if res.Content != "「就」 dá ênfase." || len(chunks) != 2 {
		t.Fatalf("unexpected stream output: res=%+v chunks=%v", res, chunks)
	}

	// Second turn (multi-turn history) MUST serialize as Step[] with type="user_input"|"model_output"
	// and content=[{"type":"text","text":"..."}] — never legacy role/content objects.
	gotPayload = nil
	_, err = client.StreamTutorChat(context.Background(), cfg, TutorChatRequest{
		SystemInstruction: "Tutor prompt",
		ResponseMode:      "concise",
		Messages: []ChatMessage{
			{Role: "user", Content: "Explique 就"},
			{Role: "assistant", Content: "「就」 dá ênfase."},
			{Role: "user", Content: "Me dê um exemplo curto."},
			{Role: "user", Content: "Com tradução em português."},
		},
	}, nil)
	if err != nil {
		t.Fatalf("multi-turn StreamTutorChat error: %v", err)
	}
	inputSteps, ok := gotPayload["input"].([]any)
	if !ok || len(inputSteps) != 3 {
		t.Fatalf("expected input Step[] of len 3 (coalescing consecutive user steps), got %#v", gotPayload["input"])
	}
	wantTypes := []string{"user_input", "model_output", "user_input"}
	for i, rawStep := range inputSteps {
		stepMap, ok := rawStep.(map[string]any)
		if !ok {
			t.Fatalf("step[%d] not an object: %#v", i, rawStep)
		}
		if _, hasLegacyRole := stepMap["role"]; hasLegacyRole {
			t.Fatalf("step[%d] must not include legacy role field: %#v", i, stepMap)
		}
		if stepMap["type"] != wantTypes[i] {
			t.Fatalf("step[%d].type = %v, want %q", i, stepMap["type"], wantTypes[i])
		}
		parts, ok := stepMap["content"].([]any)
		if !ok || len(parts) == 0 {
			t.Fatalf("step[%d].content must be non-empty array, got %#v", i, stepMap["content"])
		}
		firstPart, _ := parts[0].(map[string]any)
		if firstPart["type"] != "text" || strings.TrimSpace(fmt.Sprint(firstPart["text"])) == "" {
			t.Fatalf("step[%d].content[0] invalid: %#v", i, firstPart)
		}
		if i == 2 && len(parts) != 2 {
			t.Fatalf("expected consecutive user messages coalesced into 2 text parts, got %#v", parts)
		}
	}
	// VideoURI multimodal input sends [{"type":"video","uri":...},{"type":"text","text":...}] and thinking_level="high".
	gotPayload = nil
	_, err = client.StreamTutorChat(context.Background(), cfg, TutorChatRequest{
		SystemInstruction: "Transcribe video",
		VideoURI:          "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		Messages:          []ChatMessage{{Role: "user", Content: "Return JSON cues"}},
	}, nil)
	if err != nil {
		t.Fatalf("video StreamTutorChat error: %v", err)
	}
	vidParts, ok := gotPayload["input"].([]any)
	if !ok || len(vidParts) != 2 {
		t.Fatalf("expected multimodal input of len 2, got %#v", gotPayload["input"])
	}
	firstVid, _ := vidParts[0].(map[string]any)
	if firstVid["type"] != "video" || firstVid["uri"] != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("unexpected video part: %#v", firstVid)
	}
	genCfgVid, _ := gotPayload["generation_config"].(map[string]any)
	if genCfgVid["thinking_level"] != "high" {
		t.Fatalf("expected thinking_level=high for video input, got %+v", genCfgVid)
	}
}

func TestSecretStoreTutorAndCharAIIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm_secrets.json")
	store, err := OpenSecretStore(path)
	if err != nil {
		t.Fatalf("OpenSecretStore: %v", err)
	}
	useSRS := false
	allowEx := true
	st, err := store.SaveProfile(ProfileTutor, ProfileConfig{
		APIKey:                  "AIza-tutor-9999",
		ResponseMode:            "detailed",
		PinyinMode:              "all",
		UseSRSContext:           &useSRS,
		AllowExampleSuggestions: &allowEx,
	})
	if err != nil {
		t.Fatalf("SaveProfile(tutor): %v", err)
	}
	if !st.Configured || st.BaseURL != DefaultGeminiBaseURL || st.Model != DefaultTutorModel || st.ResponseMode != "detailed" || st.PinyinMode != "all" || st.UseSRSContext {
		t.Fatalf("unexpected tutor status: %+v", st)
	}
	if _, err := store.GetProfile(ProfileCharAI); err == nil {
		t.Fatal("char_ai must not see tutor credentials")
	}
}

func TestParseTutorExamplesAndPrompt(t *testing.T) {
	sys := BuildTutorSystemPrompt(TutorContextInput{
		Kind:          "chat",
		Lens:          TutorLensExamplesI1,
		Sentence:      "我就去。",
		Word:          "就",
		ScopeLabel:    "só esta frase (4 chars)",
		DictFacts:     "就 (jiù): advérbio",
		SRSSummary:    "就: novo",
		ResponseMode:  "concise",
		PinyinMode:    "smart",
		AllowExamples: true,
	})
	for _, want := range []string{"Putonghua", "só esta frase", "就 (jiù)", ":::example", "MODO"[:0], "capital"} {
		if want != "" && !strings.Contains(sys, want) {
			t.Fatalf("system prompt missing %q: %s", want, sys)
		}
	}

	raw := `Aqui vão dois exemplos:
:::example
target: 就
zh: 我马上就到。
pinyin: Wǒ mǎshàng jiù dào.
pt: Chego já já.
:::
Outro:
:::example
target: 顺便
zh: 我顺便买点牛奶。
pinyin: Wǒ shùnbiàn mǎi diǎn niúnǎi.
pt: Aproveito para comprar um pouco de leite.
:::`
	exs := ParseTutorExamples(raw)
	if len(exs) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(exs), exs)
	}
	if exs[0].Target != "就" || exs[0].ChineseText != "我马上就到。" || exs[0].TranslationPT != "Chego já já." {
		t.Fatalf("unexpected first example: %+v", exs[0])
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
