package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const geminiAPIRevision = "2026-05-20"

// TutorChatRequest configures a streaming chat call for the isolated Tutor profile.
type TutorChatRequest struct {
	Model                 string
	SystemInstruction     string
	Messages              []ChatMessage
	ResponseMode          string
	VideoURI              string // Optional public YouTube URL for Gemini multimodal understanding
	ThinkingLevelOverride string // Optional explicit thinking_level ("minimal"|"low"|"medium"|"high")
}

// IsGeminiBaseURL reports whether baseURL points to the official Google Gemini API host.
func IsGeminiBaseURL(baseURL string) bool {
	b := strings.ToLower(strings.TrimSpace(baseURL))
	return strings.Contains(b, "generativelanguage.googleapis.com")
}

// GeminiThinkingLevel picks a valid thinking_level for Gemini 3.5/4 models without using legacy temperature.
// gemini-4-* models reject "minimal", so concise mode maps to "low" for them and "minimal" for flash-lite.
func GeminiThinkingLevel(model, responseMode string) string {
	mode := NormalizeTutorResponseMode(responseMode)
	if mode == "detailed" {
		return "medium"
	}
	m := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(m, "gemini-4") {
		return "low"
	}
	return "minimal"
}

type geminiInteractionPayload struct {
	Model             string `json:"model"`
	SystemInstruction string `json:"system_instruction,omitempty"`
	Input             any    `json:"input"`
	Stream            bool   `json:"stream"`
	Store             bool   `json:"store"`
	GenerationConfig  struct {
		ThinkingLevel string `json:"thinking_level,omitempty"`
	} `json:"generation_config,omitempty"`
}

type geminiStepContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type geminiInputStep struct {
	Type    string              `json:"type"`
	Content []geminiStepContent `json:"content"`
}

type geminiStreamEvent struct {
	EventType string `json:"event_type"`
	Delta     *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta,omitempty"`
	Interaction *struct {
		Model string `json:"model"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error,omitempty"`
	} `json:"interaction,omitempty"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func resolveGeminiInteractionsEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	b = strings.TrimSuffix(b, "/openai")
	b = strings.TrimSuffix(b, "/v1beta")
	b = strings.TrimSuffix(b, "/v1")
	return b + "/v1/interactions"
}

func resolveGeminiModelsEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	b = strings.TrimSuffix(b, "/openai")
	b = strings.TrimSuffix(b, "/v1beta")
	b = strings.TrimSuffix(b, "/v1")
	return b + "/v1/models"
}

func buildGeminiInput(messages []ChatMessage) any {
	steps := make([]geminiInputStep, 0, len(messages))
	for _, m := range messages {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		var stepType string
		switch strings.ToLower(strings.TrimSpace(m.Role)) {
		case "assistant", "model":
			stepType = "model_output"
		case "user":
			stepType = "user_input"
		default:
			continue
		}
		part := geminiStepContent{Type: "text", Text: content}
		if n := len(steps); n > 0 && steps[n-1].Type == stepType {
			steps[n-1].Content = append(steps[n-1].Content, part)
			continue
		}
		steps = append(steps, geminiInputStep{
			Type:    stepType,
			Content: []geminiStepContent{part},
		})
	}
	if len(steps) == 0 {
		return ""
	}
	if len(steps) == 1 && steps[0].Type == "user_input" && len(steps[0].Content) == 1 {
		return steps[0].Content[0].Text
	}
	return steps
}

// StreamTutorChat streams a Tutor reply using Gemini Interactions API v1 when baseURL targets Gemini,
// or falls back to the OpenAI-compatible StreamChat path for custom providers (e.g. local Ollama).
func (c *Client) StreamTutorChat(ctx context.Context, cfg ProfileConfig, req TutorChatRequest, onDelta func(chunk string) error) (ChatResult, error) {
	if !IsGeminiBaseURL(cfg.BaseURL) {
		msgs := make([]ChatMessage, 0, len(req.Messages)+1)
		if strings.TrimSpace(req.SystemInstruction) != "" {
			msgs = append(msgs, ChatMessage{Role: "system", Content: req.SystemInstruction})
		}
		msgs = append(msgs, req.Messages...)
		temp := 0.25
		return c.StreamChat(ctx, cfg, ChatRequest{
			Model:       req.Model,
			Messages:    msgs,
			Temperature: &temp,
		}, onDelta)
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(cfg.Model)
	}
	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" || strings.TrimSpace(cfg.BaseURL) == "" || model == "" {
		return ChatResult{}, ErrProfileNotConfigured
	}

	endpoint := resolveGeminiInteractionsEndpoint(cfg.BaseURL)
	var inputPayload any = buildGeminiInput(req.Messages)
	videoURI := strings.TrimSpace(req.VideoURI)
	if videoURI != "" {
		var userText strings.Builder
		for _, m := range req.Messages {
			if strings.EqualFold(strings.TrimSpace(m.Role), "user") {
				if userText.Len() > 0 {
					userText.WriteString("\n")
				}
				userText.WriteString(strings.TrimSpace(m.Content))
			}
		}
		inputPayload = []any{
			map[string]string{"type": "video", "uri": videoURI},
			map[string]string{"type": "text", "text": userText.String()},
		}
	}
	thinkingLevel := strings.TrimSpace(req.ThinkingLevelOverride)
	if thinkingLevel == "" {
		if videoURI != "" {
			thinkingLevel = "high"
		} else {
			thinkingLevel = GeminiThinkingLevel(model, req.ResponseMode)
		}
	}
	payload := geminiInteractionPayload{
		Model:             model,
		SystemInstruction: strings.TrimSpace(req.SystemInstruction),
		Input:             inputPayload,
		Stream:            true,
		Store:             false,
	}
	payload.GenerationConfig.ThinkingLevel = thinkingLevel

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return ChatResult{}, fmt.Errorf("falha ao serializar requisição Gemini: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return ChatResult{}, fmt.Errorf("falha ao criar requisição HTTP Gemini: %w", err)
	}
	httpReq.Header.Set("x-goog-api-key", apiKey)
	httpReq.Header.Set("Api-Revision", geminiAPIRevision)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return ChatResult{Model: model}, ctx.Err()
		}
		return ChatResult{Model: model}, fmt.Errorf("falha ao conectar ao Gemini: %s", safeSanitizeError(err.Error(), apiKey))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var parsed openAIErrorResp
		errMsg := string(errBody)
		if jErr := json.Unmarshal(errBody, &parsed); jErr == nil {
			if parsed.Error != nil && parsed.Error.Message != "" {
				errMsg = parsed.Error.Message
			} else if parsed.Message != "" {
				errMsg = parsed.Message
			}
		}
		return ChatResult{Model: model}, fmt.Errorf("Gemini retornou HTTP %d: %s", resp.StatusCode, safeSanitizeError(errMsg, apiKey))
	}

	var (
		fullText      strings.Builder
		resolvedModel = model
	)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var currentEvent string
	for scanner.Scan() {
		if ctx.Err() != nil {
			return ChatResult{Content: fullText.String(), Model: resolvedModel}, ctx.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			currentEvent = ""
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}

		var ev geminiStreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		eventType := ev.EventType
		if eventType == "" {
			eventType = currentEvent
		}
		if ev.Error != nil && ev.Error.Message != "" {
			return ChatResult{Content: fullText.String(), Model: resolvedModel},
				fmt.Errorf("erro durante streaming Gemini: %s", safeSanitizeError(ev.Error.Message, apiKey))
		}
		if ev.Interaction != nil {
			if ev.Interaction.Model != "" {
				resolvedModel = ev.Interaction.Model
			}
			if ev.Interaction.Error != nil && ev.Interaction.Error.Message != "" {
				return ChatResult{Content: fullText.String(), Model: resolvedModel},
					fmt.Errorf("erro durante streaming Gemini: %s", safeSanitizeError(ev.Interaction.Error.Message, apiKey))
			}
		}
		if (eventType == "step.delta" || eventType == "content.delta") && ev.Delta != nil && ev.Delta.Type == "text" && ev.Delta.Text != "" {
			fullText.WriteString(ev.Delta.Text)
			if onDelta != nil {
				if err := onDelta(ev.Delta.Text); err != nil {
					return ChatResult{Content: fullText.String(), Model: resolvedModel}, err
				}
			}
		} else if eventType == "interaction.completed" {
			break
		}
	}

	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return ChatResult{Content: fullText.String(), Model: resolvedModel}, ctx.Err()
		}
		return ChatResult{Content: fullText.String(), Model: resolvedModel}, fmt.Errorf("erro ao ler stream SSE do Gemini: %w", err)
	}
	return ChatResult{Content: fullText.String(), Model: resolvedModel}, nil
}

// ListGeminiModels fetches available Gemini text models from GET /v1/models using x-goog-api-key.
func (c *Client) ListGeminiModels(ctx context.Context, cfg ProfileConfig) ([]string, error) {
	apiKey := strings.TrimSpace(cfg.APIKey)
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" || apiKey == "" {
		return nil, ErrProfileNotConfigured
	}
	if !IsGeminiBaseURL(baseURL) {
		return c.ListModels(ctx, cfg)
	}

	endpoint := resolveGeminiModelsEndpoint(baseURL)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("falha ao criar requisição de modelos Gemini: %w", err)
	}
	httpReq.Header.Set("x-goog-api-key", apiKey)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("falha ao buscar modelos Gemini: %s", safeSanitizeError(err.Error(), apiKey))
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("falha ao ler lista de modelos Gemini: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Gemini retornou HTTP %d ao listar modelos: %s", resp.StatusCode, safeSanitizeError(string(body), apiKey))
	}

	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("falha ao interpretar lista de modelos Gemini: %w", err)
	}
	out := make([]string, 0, len(parsed.Models))
	seen := make(map[string]bool, len(parsed.Models))
	for _, m := range parsed.Models {
		id := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
		low := strings.ToLower(id)
		if id == "" || seen[id] {
			continue
		}
		if !strings.HasPrefix(low, "gemini-") {
			continue
		}
		if strings.Contains(low, "embedding") || strings.Contains(low, "tts") || strings.Contains(low, "image") || strings.Contains(low, "transcribe") || strings.Contains(low, "decision") {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}
