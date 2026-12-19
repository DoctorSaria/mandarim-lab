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
	"time"
)

// ChatMessage represents a single role/content message in an OpenAI-compatible chat request.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Pinned  bool   `json:"-"`
}

// ChatRequest configures a chat completion request.
type ChatRequest struct {
	Model       string        `json:"model,omitempty"`
	Messages    []ChatMessage `json:"messages"`
	Temperature *float64      `json:"temperature,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
}

// ChatResult contains the accumulated assistant output and resolved model name.
type ChatResult struct {
	Content string `json:"content"`
	Model   string `json:"model"`
}

// Client is a generic OpenAI-compatible HTTP/SSE client.
type Client struct {
	httpClient *http.Client
}

// NewClient constructs a Client using the provided *http.Client (or a safe default without a rigid total timeout so SSE streams are bounded by ctx).
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       90 * time.Second,
				MaxIdleConns:          16,
				MaxIdleConnsPerHost:   8,
			},
		}
	}
	return &Client{httpClient: httpClient}
}

type openAIChatPayload struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	Temperature *float64      `json:"temperature,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Stream      bool          `json:"stream"`
}

type openAIStreamChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type openAIErrorResp struct {
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

func resolveEndpoint(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

func safeSanitizeError(raw, apiKey string) string {
	msg := strings.TrimSpace(raw)
	if len(msg) > 400 {
		msg = msg[:400] + "…"
	}
	if apiKey != "" {
		msg = strings.ReplaceAll(msg, apiKey, "[REDACTED]")
	}
	return msg
}

func validateProfileForCall(cfg ProfileConfig, req ChatRequest) (endpoint, model, apiKey string, err error) {
	apiKey = strings.TrimSpace(cfg.APIKey)
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	model = strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(cfg.Model)
	}
	if apiKey == "" || baseURL == "" || model == "" {
		return "", "", "", ErrProfileNotConfigured
	}
	return resolveEndpoint(baseURL), model, apiKey, nil
}

// StreamChat sends a streaming SSE chat completion request and calls onDelta for each text chunk.
// If ctx is cancelled mid-stream, it returns the accumulated partial content alongside ctx.Err().
func (c *Client) StreamChat(ctx context.Context, cfg ProfileConfig, req ChatRequest, onDelta func(chunk string) error) (ChatResult, error) {
	endpoint, model, apiKey, err := validateProfileForCall(cfg, req)
	if err != nil {
		return ChatResult{}, err
	}

	payload := openAIChatPayload{
		Model:       model,
		Messages:    req.Messages,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
		Stream:      true,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return ChatResult{}, fmt.Errorf("falha ao serializar requisição LLM: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return ChatResult{}, fmt.Errorf("falha ao criar requisição HTTP LLM: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return ChatResult{Model: model}, ctx.Err()
		}
		return ChatResult{Model: model}, fmt.Errorf("falha ao conectar ao provedor LLM: %s", safeSanitizeError(err.Error(), apiKey))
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
		return ChatResult{Model: model}, fmt.Errorf("provedor LLM retornou HTTP %d: %s", resp.StatusCode, safeSanitizeError(errMsg, apiKey))
	}

	var (
		fullText      strings.Builder
		resolvedModel = model
	)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ChatResult{Content: fullText.String(), Model: resolvedModel}, ctx.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}

		var chunk openAIStreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return ChatResult{Content: fullText.String(), Model: resolvedModel},
				fmt.Errorf("erro durante streaming LLM: %s", safeSanitizeError(chunk.Error.Message, apiKey))
		}
		if chunk.Model != "" {
			resolvedModel = chunk.Model
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			delta = chunk.Choices[0].Message.Content
		}
		if delta == "" {
			continue
		}
		fullText.WriteString(delta)
		if onDelta != nil {
			if err := onDelta(delta); err != nil {
				return ChatResult{Content: fullText.String(), Model: resolvedModel}, err
			}
		}
	}

	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return ChatResult{Content: fullText.String(), Model: resolvedModel}, ctx.Err()
		}
		return ChatResult{Content: fullText.String(), Model: resolvedModel}, fmt.Errorf("erro ao ler stream SSE do LLM: %w", err)
	}
	return ChatResult{Content: fullText.String(), Model: resolvedModel}, nil
}

// Chat sends a non-streaming chat completion request and returns the assistant message.
func (c *Client) Chat(ctx context.Context, cfg ProfileConfig, req ChatRequest) (ChatResult, error) {
	endpoint, model, apiKey, err := validateProfileForCall(cfg, req)
	if err != nil {
		return ChatResult{}, err
	}

	payload := openAIChatPayload{
		Model:       model,
		Messages:    req.Messages,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
		Stream:      false,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return ChatResult{}, fmt.Errorf("falha ao serializar requisição LLM: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return ChatResult{}, fmt.Errorf("falha ao criar requisição HTTP LLM: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return ChatResult{Model: model}, ctx.Err()
		}
		return ChatResult{Model: model}, fmt.Errorf("falha ao conectar ao provedor LLM: %s", safeSanitizeError(err.Error(), apiKey))
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return ChatResult{Model: model}, fmt.Errorf("falha ao ler resposta LLM: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ChatResult{Model: model}, fmt.Errorf("provedor LLM retornou HTTP %d: %s", resp.StatusCode, safeSanitizeError(string(respBody), apiKey))
	}

	var chunk openAIStreamChunk
	if err := json.Unmarshal(respBody, &chunk); err != nil {
		return ChatResult{Model: model}, fmt.Errorf("falha ao interpretar resposta LLM: %w", err)
	}
	resolvedModel := model
	if chunk.Model != "" {
		resolvedModel = chunk.Model
	}
	if len(chunk.Choices) == 0 {
		return ChatResult{Model: resolvedModel}, fmt.Errorf("provedor LLM não retornou escolhas")
	}
	content := chunk.Choices[0].Message.Content
	if content == "" {
		content = chunk.Choices[0].Delta.Content
	}
	return ChatResult{Content: content, Model: resolvedModel}, nil
}

// ListModels fetches available model IDs from an OpenAI-compatible GET <base_url>/models endpoint.
func (c *Client) ListModels(ctx context.Context, cfg ProfileConfig) ([]string, error) {
	apiKey := strings.TrimSpace(cfg.APIKey)
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" || apiKey == "" {
		return nil, ErrProfileNotConfigured
	}
	endpoint := strings.TrimSuffix(baseURL, "/chat/completions") + "/models"

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("falha ao criar requisição de modelos: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("falha ao buscar modelos: %s", safeSanitizeError(err.Error(), apiKey))
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("falha ao ler lista de modelos: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provedor LLM retornou HTTP %d ao listar modelos: %s", resp.StatusCode, safeSanitizeError(string(body), apiKey))
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("falha ao interpretar lista de modelos: %w", err)
	}
	out := make([]string, 0, len(parsed.Data))
	seen := make(map[string]bool, len(parsed.Data))
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}
