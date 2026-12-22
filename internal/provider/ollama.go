package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

const ollamaProviderName = "ollama"

// OllamaProvider translates OpenAI chat completion requests to Ollama's native /api/chat API.
type OllamaProvider struct {
	endpoint     string
	defaultModel string
	defaultThink bool
	client       *http.Client
}

// NewOllamaProvider constructs an OllamaProvider targeting cfg.BaseURL/api/chat.
func NewOllamaProvider(cfg OllamaConfig) *OllamaProvider {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultOllamaBaseURL
	}
	return &OllamaProvider{
		endpoint:     baseURL + "/api/chat",
		defaultModel: strings.TrimSpace(cfg.DefaultModel),
		defaultThink: cfg.DefaultThink,
		client:       defaultHTTPClient(),
	}
}

type ollamaChatRequest struct {
	Model    string          `json:"model"`
	Messages []model.Message `json:"messages"`
	Stream   bool            `json:"stream"`
	Think    bool            `json:"think"`
	Options  *ollamaOptions  `json:"options,omitempty"`
}

type ollamaOptions struct {
	Temperature *float64 `json:"temperature,omitempty"`
	NumPredict  *int     `json:"num_predict,omitempty"`
}

type ollamaChatResponse struct {
	Model           string        `json:"model"`
	CreatedAt       string        `json:"created_at"`
	Message         model.Message `json:"message"`
	Done            bool          `json:"done"`
	DoneReason      string        `json:"done_reason"`
	PromptEvalCount int           `json:"prompt_eval_count"`
	EvalCount       int           `json:"eval_count"`
	Error           string        `json:"error,omitempty"`
}

func (p *OllamaProvider) ChatCompletion(ctx context.Context, req model.ChatCompletionRequest) (*model.ChatCompletionResponse, error) {
	resolvedModel, err := validateChatRequest(req, p.defaultModel)
	if err != nil {
		return nil, err
	}

	payload := p.buildRequest(req, resolvedModel, false)
	resp, err := doJSONPost(ctx, p.client, ollamaProviderName, p.endpoint, "", "application/json", payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var oResp ollamaChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&oResp); err != nil {
		return nil, fmt.Errorf("ollama decode response: %w", err)
	}
	if oResp.Error != "" {
		return nil, &ProviderError{
			Provider:   ollamaProviderName,
			StatusCode: resp.StatusCode,
			Message:    oResp.Error,
			Type:       "upstream_error",
		}
	}

	return translateOllamaResponse(oResp, resolvedModel), nil
}

func (p *OllamaProvider) ChatCompletionStream(ctx context.Context, req model.ChatCompletionRequest) (<-chan model.StreamEvent, error) {
	resolvedModel, err := validateChatRequest(req, p.defaultModel)
	if err != nil {
		return nil, err
	}

	payload := p.buildRequest(req, resolvedModel, true)
	resp, err := doJSONPost(ctx, p.client, ollamaProviderName, p.endpoint, "", "application/x-ndjson", payload)
	if err != nil {
		return nil, err
	}

	ch := make(chan model.StreamEvent)
	go p.readStream(ctx, resp, resolvedModel, ch)
	return ch, nil
}

func (p *OllamaProvider) readStream(ctx context.Context, resp *http.Response, fallbackModel string, ch chan<- model.StreamEvent) {
	defer resp.Body.Close()
	defer close(ch)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), maxStreamLineBytes)

	completionID := newCompletionID()
	sentRole := false

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var oChunk ollamaChatResponse
		if err := json.Unmarshal(line, &oChunk); err != nil {
			sendStreamEvent(ctx, ch, model.StreamEvent{Err: fmt.Errorf("ollama decode stream chunk: %w", err)})
			return
		}
		if oChunk.Error != "" {
			sendStreamEvent(ctx, ch, model.StreamEvent{Err: &ProviderError{
				Provider:   ollamaProviderName,
				StatusCode: resp.StatusCode,
				Message:    oChunk.Error,
				Type:       "upstream_error",
			}})
			return
		}

		modelName := fallbackModel
		if oChunk.Model != "" {
			modelName = oChunk.Model
		}
		created := parseCreatedUnix(oChunk.CreatedAt)
		role := oChunk.Message.Role
		if role == "" {
			role = "assistant"
		}

		if oChunk.Message.Content != "" || (!oChunk.Done && !sentRole) {
			delta := model.MessageDelta{Content: oChunk.Message.Content}
			if !sentRole {
				delta.Role = role
				sentRole = true
			}
			chunk := &model.ChatCompletionChunk{
				ID:      completionID,
				Object:  "chat.completion.chunk",
				Created: created,
				Model:   modelName,
				Choices: []model.ChunkChoice{{
					Index:        0,
					Delta:        delta,
					FinishReason: nil,
				}},
			}
			if !sendStreamEvent(ctx, ch, model.StreamEvent{Chunk: chunk}) {
				return
			}
		}

		if !oChunk.Done {
			continue
		}

		finishReason := oChunk.DoneReason
		if finishReason == "" {
			finishReason = "stop"
		}
		var finalDelta model.MessageDelta
		if !sentRole {
			finalDelta.Role = role
		}
		var usage *model.Usage
		if oChunk.PromptEvalCount > 0 || oChunk.EvalCount > 0 {
			usage = &model.Usage{
				PromptTokens:     oChunk.PromptEvalCount,
				CompletionTokens: oChunk.EvalCount,
				TotalTokens:      oChunk.PromptEvalCount + oChunk.EvalCount,
			}
		}
		finalChunk := &model.ChatCompletionChunk{
			ID:      completionID,
			Object:  "chat.completion.chunk",
			Created: created,
			Model:   modelName,
			Choices: []model.ChunkChoice{{
				Index:        0,
				Delta:        finalDelta,
				FinishReason: &finishReason,
			}},
			Usage: usage,
		}
		sendStreamEvent(ctx, ch, model.StreamEvent{Chunk: finalChunk})
		return
	}

	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		sendStreamEvent(ctx, ch, model.StreamEvent{Err: fmt.Errorf("ollama read stream: %w", err)})
	}
}

func (p *OllamaProvider) buildRequest(req model.ChatCompletionRequest, resolvedModel string, stream bool) ollamaChatRequest {
	think := p.defaultThink
	if req.Think != nil {
		think = *req.Think
	}

	var opts *ollamaOptions
	if req.Temperature != nil || req.MaxTokens != nil {
		opts = &ollamaOptions{
			Temperature: req.Temperature,
			NumPredict:  req.MaxTokens,
		}
	}

	return ollamaChatRequest{
		Model:    resolvedModel,
		Messages: req.Messages,
		Stream:   stream,
		Think:    think,
		Options:  opts,
	}
}

func translateOllamaResponse(oResp ollamaChatResponse, fallbackModel string) *model.ChatCompletionResponse {
	modelName := fallbackModel
	if oResp.Model != "" {
		modelName = oResp.Model
	}
	role := oResp.Message.Role
	if role == "" {
		role = "assistant"
	}
	finishReason := oResp.DoneReason
	if finishReason == "" {
		finishReason = "stop"
	}

	var usage *model.Usage
	if oResp.PromptEvalCount > 0 || oResp.EvalCount > 0 {
		usage = &model.Usage{
			PromptTokens:     oResp.PromptEvalCount,
			CompletionTokens: oResp.EvalCount,
			TotalTokens:      oResp.PromptEvalCount + oResp.EvalCount,
		}
	}

	return &model.ChatCompletionResponse{
		ID:      newCompletionID(),
		Object:  "chat.completion",
		Created: parseCreatedUnix(oResp.CreatedAt),
		Model:   modelName,
		Choices: []model.Choice{{
			Index: 0,
			Message: model.Message{
				Role:    role,
				Content: oResp.Message.Content,
			},
			FinishReason: finishReason,
		}},
		Usage: usage,
	}
}

func parseCreatedUnix(raw string) int64 {
	if raw != "" {
		if ts, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return ts.Unix()
		}
	}
	return time.Now().Unix()
}

func sendStreamEvent(ctx context.Context, ch chan<- model.StreamEvent, ev model.StreamEvent) bool {
	select {
	case ch <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}
