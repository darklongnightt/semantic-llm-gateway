package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

func TestOpenAIProvider_ChatCompletion(t *testing.T) {
	tests := []struct {
		name       string
		kind       ProviderKind
		apiKey     string
		req        model.ChatCompletionRequest
		assertBody func(t *testing.T, raw map[string]any, authHeader string)
		statusCode int
		respBody   string
		wantErr    error
		wantReply  string
	}{
		{
			name:   "gemini strips store, stream_options, and think",
			kind:   ProviderKindGemini,
			apiKey: "gem-key",
			req: model.ChatCompletionRequest{
				Model:         "gemini-2.5-flash",
				Messages:      []model.Message{{Role: "user", Content: "hello"}},
				Store:         boolPtr(true),
				StreamOptions: &model.StreamOptions{IncludeUsage: true},
				Think:         boolPtr(false),
				MaxTokens:     intPtr(256),
			},
			assertBody: func(t *testing.T, raw map[string]any, authHeader string) {
				if authHeader != "Bearer gem-key" {
					t.Fatalf("Authorization = %q, want Bearer gem-key", authHeader)
				}
				for _, forbidden := range []string{"store", "stream_options", "think"} {
					if _, exists := raw[forbidden]; exists {
						t.Fatalf("gemini payload must strip %q, got %v", forbidden, raw)
					}
				}
				if raw["max_tokens"] != float64(256) {
					t.Fatalf("max_tokens = %v, want 256", raw["max_tokens"])
				}
			},
			statusCode: http.StatusOK,
			respBody:   `{"id":"chatcmpl-1","object":"chat.completion","created":1700000000,"model":"gemini-2.5-flash","choices":[{"index":0,"message":{"role":"assistant","content":"hi from gemini"},"finish_reason":"stop"}]}`,
			wantReply:  "hi from gemini",
		},
		{
			name:   "groq strips store and think but preserves stream_options",
			kind:   ProviderKindGroq,
			apiKey: "groq-key",
			req: model.ChatCompletionRequest{
				Model:         "llama-3.3-70b-versatile",
				Messages:      []model.Message{{Role: "user", Content: "hello"}},
				Store:         boolPtr(true),
				StreamOptions: &model.StreamOptions{IncludeUsage: true},
				Think:         boolPtr(true),
			},
			assertBody: func(t *testing.T, raw map[string]any, authHeader string) {
				if authHeader != "Bearer groq-key" {
					t.Fatalf("Authorization = %q, want Bearer groq-key", authHeader)
				}
				if _, exists := raw["store"]; exists {
					t.Fatalf("groq payload must strip store")
				}
				if _, exists := raw["think"]; exists {
					t.Fatalf("groq payload must strip think")
				}
				if _, exists := raw["stream_options"]; !exists {
					t.Fatalf("groq payload should preserve stream_options")
				}
			},
			statusCode: http.StatusOK,
			respBody:   `{"id":"chatcmpl-2","object":"chat.completion","created":1700000000,"model":"llama-3.3-70b-versatile","choices":[{"index":0,"message":{"role":"assistant","content":"hi from groq"},"finish_reason":"stop"}]}`,
			wantReply:  "hi from groq",
		},
		{
			name:   "maps 429 rate limit to ErrRateLimited",
			kind:   ProviderKindGroq,
			apiKey: "groq-key",
			req: model.ChatCompletionRequest{
				Model:    "llama-3.3-70b-versatile",
				Messages: []model.Message{{Role: "user", Content: "hello"}},
			},
			statusCode: http.StatusTooManyRequests,
			respBody:   `{"error":{"message":"rate limit exceeded","type":"rate_limit_error"}}`,
			wantErr:    model.ErrRateLimited,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1beta/openai/chat/completions" {
					t.Fatalf("path = %q, want /v1beta/openai/chat/completions", r.URL.Path)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("read body: %v", err)
				}
				var raw map[string]any
				if err := json.Unmarshal(body, &raw); err != nil {
					t.Fatalf("unmarshal body: %v", err)
				}
				if tc.assertBody != nil {
					tc.assertBody(t, raw, r.Header.Get("Authorization"))
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statusCode)
				_, _ = io.WriteString(w, tc.respBody)
			}))
			defer srv.Close()

			p := NewOpenAIProvider(OpenAIConfig{
				Kind:    tc.kind,
				BaseURL: srv.URL + "/v1beta/openai/",
				APIKey:  tc.apiKey,
			})

			resp, err := p.ChatCompletion(context.Background(), tc.req)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(resp.Choices) != 1 || resp.Choices[0].Message.Content != tc.wantReply {
				t.Fatalf("choices = %+v, want %q", resp.Choices, tc.wantReply)
			}
		})
	}
}

func TestOpenAIProvider_KindDetectionAndHelpers(t *testing.T) {
	gem := NewGeminiProvider("k1", "gemini-2.5-flash")
	if gem.kind != ProviderKindGemini || gem.endpoint != "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions" {
		t.Fatalf("unexpected gemini config: kind=%q endpoint=%q", gem.kind, gem.endpoint)
	}

	groq := NewGroqProvider("k2", "llama-3.3-70b-versatile")
	if groq.kind != ProviderKindGroq || groq.endpoint != "https://api.groq.com/openai/v1/chat/completions" {
		t.Fatalf("unexpected groq config: kind=%q endpoint=%q", groq.kind, groq.endpoint)
	}

	inferredGem := NewOpenAIProvider(OpenAIConfig{
		BaseURL: GeminiOpenAIBaseURL,
	})
	if inferredGem.kind != ProviderKindGemini {
		t.Fatalf("expected inferred Gemini kind, got %q", inferredGem.kind)
	}
}

func TestOpenAIProvider_ChatCompletionStream(t *testing.T) {
	tests := []struct {
		name          string
		kind          ProviderKind
		sseBody       string
		statusCode    int
		wantInitErr   error
		wantStreamErr bool
		wantText      string
		wantFinish    string
	}{
		{
			name:       "parses SSE stream with comments and DONE",
			kind:       ProviderKindGemini,
			statusCode: http.StatusOK,
			sseBody: strings.Join([]string{
				`: keepalive`,
				``,
				`data: {"id":"cmpl-1","object":"chat.completion.chunk","created":1700000000,"model":"gemini-2.5-flash","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"},"finish_reason":null}]}`,
				``,
				`data: {"id":"cmpl-1","object":"chat.completion.chunk","created":1700000000,"model":"gemini-2.5-flash","choices":[{"index":0,"delta":{"content":"lo!"},"finish_reason":null}]}`,
				``,
				`data: {"id":"cmpl-1","object":"chat.completion.chunk","created":1700000000,"model":"gemini-2.5-flash","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
				``,
				`data: [DONE]`,
				``,
			}, "\n"),
			wantText:   "Hello!",
			wantFinish: "stop",
		},
		{
			name:       "handles mid-stream SSE error payload",
			kind:       ProviderKindGroq,
			statusCode: http.StatusOK,
			sseBody: strings.Join([]string{
				`data: {"error":{"message":"upstream timeout","type":"server_error"}}`,
				``,
			}, "\n"),
			wantStreamErr: true,
		},
		{
			name:        "returns unauthorized error on 401 before stream starts",
			kind:        ProviderKindGemini,
			statusCode:  http.StatusUnauthorized,
			sseBody:     `{"error":{"message":"invalid api key"}}`,
			wantInitErr: model.ErrUnauthorized,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.statusCode == http.StatusOK && tc.kind == ProviderKindGemini {
					var raw map[string]any
					_ = json.NewDecoder(r.Body).Decode(&raw)
					if _, exists := raw["stream_options"]; exists {
						t.Fatalf("gemini streaming request must strip stream_options")
					}
					if _, exists := raw["store"]; exists {
						t.Fatalf("gemini streaming request must strip store")
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(tc.statusCode)
				_, _ = io.WriteString(w, tc.sseBody)
			}))
			defer srv.Close()

			p := NewOpenAIProvider(OpenAIConfig{
				Kind:    tc.kind,
				BaseURL: srv.URL,
				APIKey:  "test-key",
			})

			ch, err := p.ChatCompletionStream(context.Background(), model.ChatCompletionRequest{
				Model:         "test-model",
				Messages:      []model.Message{{Role: "user", Content: "hi"}},
				Stream:        true,
				Store:         boolPtr(true),
				StreamOptions: &model.StreamOptions{IncludeUsage: true},
			})
			if tc.wantInitErr != nil {
				if !errors.Is(err, tc.wantInitErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantInitErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var text strings.Builder
			var finishReason string
			var streamErr error

			for ev := range ch {
				if ev.Err != nil {
					streamErr = ev.Err
					continue
				}
				if ev.Chunk == nil {
					continue
				}
				if len(ev.Chunk.Choices) > 0 {
					text.WriteString(ev.Chunk.Choices[0].Delta.Content)
					if ev.Chunk.Choices[0].FinishReason != nil {
						finishReason = *ev.Chunk.Choices[0].FinishReason
					}
				}
			}

			if tc.wantStreamErr {
				if streamErr == nil {
					t.Fatal("expected stream error, got nil")
				}
				return
			}
			if streamErr != nil {
				t.Fatalf("unexpected stream error: %v", streamErr)
			}
			if text.String() != tc.wantText {
				t.Fatalf("text = %q, want %q", text.String(), tc.wantText)
			}
			if finishReason != tc.wantFinish {
				t.Fatalf("finishReason = %q, want %q", finishReason, tc.wantFinish)
			}
		})
	}
}

func TestOpenAIProvider_ChatCompletionStream_CancelContext(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprint(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"},\"finish_reason\":null}]}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()

	p := NewOpenAIProvider(OpenAIConfig{BaseURL: srv.URL, APIKey: "k"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch, err := p.ChatCompletionStream(ctx, model.ChatCompletionRequest{
		Model:    "m",
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	<-started
	<-ch
	cancel()

	select {
	case _, ok := <-ch:
		if ok {
			for range ch {
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream channel did not close after context cancellation")
	}
}
