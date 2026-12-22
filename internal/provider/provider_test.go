package provider

import (
	"errors"
	"net/http"
	"testing"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

func TestValidateChatRequest(t *testing.T) {
	tests := []struct {
		name         string
		req          model.ChatCompletionRequest
		defaultModel string
		wantModel    string
		wantErr      error
	}{
		{
			name: "uses explicit request model",
			req: model.ChatCompletionRequest{
				Model:    "gpt-4o",
				Messages: []model.Message{{Role: "user", Content: "hi"}},
			},
			defaultModel: "qwen3.5:4b",
			wantModel:    "gpt-4o",
		},
		{
			name: "falls back to default model",
			req: model.ChatCompletionRequest{
				Messages: []model.Message{{Role: "user", Content: "hi"}},
			},
			defaultModel: "qwen3.5:4b",
			wantModel:    "qwen3.5:4b",
		},
		{
			name: "missing model returns ErrInvalidRequest",
			req: model.ChatCompletionRequest{
				Messages: []model.Message{{Role: "user", Content: "hi"}},
			},
			wantErr: model.ErrInvalidRequest,
		},
		{
			name: "empty messages returns ErrInvalidRequest",
			req: model.ChatCompletionRequest{
				Model: "qwen3.5:4b",
			},
			wantErr: model.ErrInvalidRequest,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validateChatRequest(tc.req, tc.defaultModel)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.wantModel {
				t.Fatalf("model = %q, want %q", got, tc.wantModel)
			}
		})
	}
}

func TestMapHTTPStatusToError(t *testing.T) {
	tests := []struct {
		name         string
		statusCode   int
		body         string
		wantSentinel error
		wantMsg      string
	}{
		{
			name:         "429 maps to ErrRateLimited with OpenAI message",
			statusCode:   http.StatusTooManyRequests,
			body:         `{"error":{"message":"rate limit hit","type":"rate_limit_error","code":"429"}}`,
			wantSentinel: model.ErrRateLimited,
			wantMsg:      "rate limit hit",
		},
		{
			name:         "401 maps to ErrUnauthorized",
			statusCode:   http.StatusUnauthorized,
			body:         `{"error":{"message":"invalid api key"}}`,
			wantSentinel: model.ErrUnauthorized,
			wantMsg:      "invalid api key",
		},
		{
			name:         "400 maps to ErrInvalidRequest with Ollama error",
			statusCode:   http.StatusBadRequest,
			body:         `{"error":"model not found"}`,
			wantSentinel: model.ErrInvalidRequest,
			wantMsg:      "model not found",
		},
		{
			name:         "503 maps to ErrProviderUnavailable with plain text",
			statusCode:   http.StatusServiceUnavailable,
			body:         `backend overloaded`,
			wantSentinel: model.ErrProviderUnavailable,
			wantMsg:      "backend overloaded",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := mapHTTPStatusToError("test", tc.statusCode, []byte(tc.body))
			if !errors.Is(err, tc.wantSentinel) {
				t.Fatalf("err = %v, want sentinel %v", err, tc.wantSentinel)
			}
			var pe *ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("expected *ProviderError, got %T", err)
			}
			if pe.Message != tc.wantMsg {
				t.Fatalf("message = %q, want %q", pe.Message, tc.wantMsg)
			}
		})
	}
}
