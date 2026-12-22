package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

// OpenAIProvider calls OpenAI-compatible /chat/completions endpoints (Groq, Gemini, etc.).
type OpenAIProvider struct {
	name         string
	kind         ProviderKind
	endpoint     string
	apiKey       string
	defaultModel string
	client       *http.Client
}

// NewOpenAIProvider constructs a configurable OpenAI-compatible cloud adapter.
func NewOpenAIProvider(cfg OpenAIConfig) *OpenAIProvider {
	kind := cfg.Kind
	lowerURL := strings.ToLower(strings.TrimSpace(cfg.BaseURL))
	if kind == ProviderKindGeneric {
		switch {
		case strings.Contains(lowerURL, "generativelanguage.googleapis.com"):
			kind = ProviderKindGemini
		case strings.Contains(lowerURL, "api.groq.com"):
			kind = ProviderKindGroq
		}
	}

	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		switch kind {
		case ProviderKindGroq:
			baseURL = GroqBaseURL
		case ProviderKindGemini:
			baseURL = strings.TrimRight(GeminiOpenAIBaseURL, "/")
		}
	}

	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		if kind != "" {
			name = string(kind)
		} else {
			name = "openai"
		}
	}

	return &OpenAIProvider{
		name:         name,
		kind:         kind,
		endpoint:     baseURL + "/chat/completions",
		apiKey:       strings.TrimSpace(cfg.APIKey),
		defaultModel: strings.TrimSpace(cfg.DefaultModel),
		client:       defaultHTTPClient(),
	}
}

// NewGroqProvider returns an OpenAIProvider configured for Groq.
func NewGroqProvider(apiKey, defaultModel string) *OpenAIProvider {
	return NewOpenAIProvider(OpenAIConfig{
		Name:         "groq",
		Kind:         ProviderKindGroq,
		BaseURL:      GroqBaseURL,
		APIKey:       apiKey,
		DefaultModel: defaultModel,
	})
}

// NewGeminiProvider returns an OpenAIProvider configured for Gemini's OpenAI endpoint.
func NewGeminiProvider(apiKey, defaultModel string) *OpenAIProvider {
	return NewOpenAIProvider(OpenAIConfig{
		Name:         "gemini",
		Kind:         ProviderKindGemini,
		BaseURL:      GeminiOpenAIBaseURL,
		APIKey:       apiKey,
		DefaultModel: defaultModel,
	})
}

func (p *OpenAIProvider) ChatCompletion(ctx context.Context, req model.ChatCompletionRequest) (*model.ChatCompletionResponse, error) {
	resolvedModel, err := validateChatRequest(req, p.defaultModel)
	if err != nil {
		return nil, err
	}

	payload := p.normalizeRequest(req, resolvedModel, false)
	resp, err := doJSONPost(ctx, p.client, p.name, p.endpoint, p.apiKey, "application/json", payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var out model.ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("%s decode response: %w", p.name, err)
	}
	return &out, nil
}

func (p *OpenAIProvider) ChatCompletionStream(ctx context.Context, req model.ChatCompletionRequest) (<-chan model.StreamEvent, error) {
	resolvedModel, err := validateChatRequest(req, p.defaultModel)
	if err != nil {
		return nil, err
	}

	payload := p.normalizeRequest(req, resolvedModel, true)
	resp, err := doJSONPost(ctx, p.client, p.name, p.endpoint, p.apiKey, "text/event-stream", payload)
	if err != nil {
		return nil, err
	}

	ch := make(chan model.StreamEvent)
	go p.readSSEStream(ctx, resp, ch)
	return ch, nil
}

func (p *OpenAIProvider) normalizeRequest(req model.ChatCompletionRequest, resolvedModel string, stream bool) model.ChatCompletionRequest {
	req.Model = resolvedModel
	req.Stream = stream
	req.Think = nil

	switch p.kind {
	case ProviderKindGemini:
		// Gemini's OpenAI-compatible endpoint rejects store and stream_options fields.
		req.Store = nil
		req.StreamOptions = nil
	case ProviderKindGroq:
		req.Store = nil
	}

	return req
}

func (p *OpenAIProvider) readSSEStream(ctx context.Context, resp *http.Response, ch chan<- model.StreamEvent) {
	defer resp.Body.Close()
	defer close(ch)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), maxStreamLineBytes)

	var dataBuf strings.Builder
	flushEvent := func() bool {
		if dataBuf.Len() == 0 {
			return false
		}
		payload := strings.TrimSpace(dataBuf.String())
		dataBuf.Reset()
		if payload == "" {
			return false
		}
		if payload == "[DONE]" {
			return true
		}

		var errEnv openAIErrorEnvelope
		if err := json.Unmarshal([]byte(payload), &errEnv); err == nil && errEnv.Error != nil && errEnv.Error.Message != "" {
			sendStreamEvent(ctx, ch, model.StreamEvent{
				Err: mapHTTPStatusToError(p.name, http.StatusBadGateway, []byte(payload)),
			})
			return true
		}

		var chunk model.ChatCompletionChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			sendStreamEvent(ctx, ch, model.StreamEvent{
				Err: fmt.Errorf("%s decode stream chunk: %w", p.name, err),
			})
			return true
		}

		return !sendStreamEvent(ctx, ch, model.StreamEvent{Chunk: &chunk})
	}

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if flushEvent() {
				return
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "data:") {
			val := strings.TrimPrefix(line, "data:")
			if len(val) > 0 && val[0] == ' ' {
				val = val[1:]
			}
			if dataBuf.Len() > 0 {
				dataBuf.WriteByte('\n')
			}
			dataBuf.WriteString(val)
		}
	}

	if dataBuf.Len() > 0 {
		if flushEvent() {
			return
		}
	}

	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		sendStreamEvent(ctx, ch, model.StreamEvent{Err: fmt.Errorf("%s read stream: %w", p.name, err)})
	}
}
