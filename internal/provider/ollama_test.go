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

func boolPtr(b bool) *bool        { return &b }
func floatPtr(f float64) *float64 { return &f }
func intPtr(i int) *int           { return &i }

func TestOllamaProvider_ChatCompletion(t *testing.T) {
	tests := []struct {
		name         string
		defaultThink bool
		req          model.ChatCompletionRequest
		handler      func(t *testing.T, r *http.Request, raw map[string]any, w http.ResponseWriter)
		wantErr      error
		wantContent  string
		wantThinkVal bool
		wantTokens   int
	}{
		{
			name:         "defaults think false and translates response",
			defaultThink: false,
			req: model.ChatCompletionRequest{
				Model:       "qwen3.5:4b",
				Messages:    []model.Message{{Role: "user", Content: "ping"}},
				Temperature: floatPtr(0.2),
				MaxTokens:   intPtr(64),
			},
			wantThinkVal: false,
			handler: func(t *testing.T, r *http.Request, raw map[string]any, w http.ResponseWriter) {
				if r.URL.Path != "/api/chat" {
					t.Fatalf("path = %q, want /api/chat", r.URL.Path)
				}
				if stream, ok := raw["stream"].(bool); !ok || stream {
					t.Fatalf("stream = %v, want explicit false", raw["stream"])
				}
				opts, ok := raw["options"].(map[string]any)
				if !ok {
					t.Fatalf("expected options object, got %T", raw["options"])
				}
				if opts["num_predict"] != float64(64) {
					t.Fatalf("num_predict = %v, want 64", opts["num_predict"])
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{
					"model":"qwen3.5:4b",
					"created_at":"2026-01-01T00:00:00Z",
					"message":{"role":"assistant","content":"pong"},
					"done":true,
					"done_reason":"stop",
					"prompt_eval_count":5,
					"eval_count":2
				}`)
			},
			wantContent: "pong",
			wantTokens:  7,
		},
		{
			name:         "explicit think true overrides default false",
			defaultThink: false,
			req: model.ChatCompletionRequest{
				Model:    "qwen3.5:4b",
				Messages: []model.Message{{Role: "user", Content: "reason carefully"}},
				Think:    boolPtr(true),
			},
			wantThinkVal: true,
			handler: func(t *testing.T, _ *http.Request, _ map[string]any, w http.ResponseWriter) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{
					"model":"qwen3.5:4b",
					"created_at":"2026-01-01T00:00:00Z",
					"message":{"role":"assistant","content":"42"},
					"done":true,
					"done_reason":"stop",
					"prompt_eval_count":8,
					"eval_count":4
				}`)
			},
			wantContent: "42",
			wantTokens:  12,
		},
		{
			name:         "explicit think false overrides default true",
			defaultThink: true,
			req: model.ChatCompletionRequest{
				Model:    "qwen3.5:4b",
				Messages: []model.Message{{Role: "user", Content: "fast"}},
				Think:    boolPtr(false),
			},
			wantThinkVal: false,
			handler: func(t *testing.T, _ *http.Request, _ map[string]any, w http.ResponseWriter) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{
					"model":"qwen3.5:4b",
					"message":{"role":"assistant","content":"ok"},
					"done":true,
					"done_reason":"stop"
				}`)
			},
			wantContent: "ok",
		},
		{
			name: "maps 503 to ErrProviderUnavailable",
			req: model.ChatCompletionRequest{
				Model:    "qwen3.5:4b",
				Messages: []model.Message{{Role: "user", Content: "hi"}},
			},
			handler: func(t *testing.T, _ *http.Request, _ map[string]any, w http.ResponseWriter) {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":"model loading"}`)
			},
			wantErr: model.ErrProviderUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("read body: %v", err)
				}
				var raw map[string]any
				if err := json.Unmarshal(body, &raw); err != nil {
					t.Fatalf("unmarshal request: %v", err)
				}
				if tc.wantErr == nil {
					thinkVal, ok := raw["think"].(bool)
					if !ok {
						t.Fatalf("expected explicit boolean think field, got %v", raw["think"])
					}
					if thinkVal != tc.wantThinkVal {
						t.Fatalf("think = %v, want %v", thinkVal, tc.wantThinkVal)
					}
				}
				tc.handler(t, r, raw, w)
			}))
			defer srv.Close()

			p := NewOllamaProvider(OllamaConfig{
				BaseURL:      srv.URL,
				DefaultModel: "qwen3.5:4b",
				DefaultThink: tc.defaultThink,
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
			if resp.Object != "chat.completion" {
				t.Fatalf("object = %q, want chat.completion", resp.Object)
			}
			if len(resp.Choices) != 1 || resp.Choices[0].Message.Content != tc.wantContent {
				t.Fatalf("choices = %+v, want content %q", resp.Choices, tc.wantContent)
			}
			if tc.wantTokens > 0 {
				if resp.Usage == nil || resp.Usage.TotalTokens != tc.wantTokens {
					t.Fatalf("usage = %+v, want total %d", resp.Usage, tc.wantTokens)
				}
			}
		})
	}
}

func TestOllamaProvider_ChatCompletionStream(t *testing.T) {
	tests := []struct {
		name           string
		ndjson         string
		statusCode     int
		wantInitErr    error
		wantStreamErr  bool
		wantText       string
		wantFinish     string
		wantTotalToken int
	}{
		{
			name:       "translates NDJSON lines into OpenAI chunks",
			statusCode: http.StatusOK,
			ndjson: strings.Join([]string{
				`{"model":"qwen3.5:4b","created_at":"2026-01-01T00:00:00Z","message":{"role":"assistant","content":"Hello"},"done":false}`,
				`{"model":"qwen3.5:4b","created_at":"2026-01-01T00:00:01Z","message":{"role":"assistant","content":" world"},"done":false}`,
				`{"model":"qwen3.5:4b","created_at":"2026-01-01T00:00:02Z","message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","prompt_eval_count":4,"eval_count":2}`,
			}, "\n") + "\n",
			wantText:       "Hello world",
			wantFinish:     "stop",
			wantTotalToken: 6,
		},
		{
			name:       "surfaces mid-stream ollama error",
			statusCode: http.StatusOK,
			ndjson: strings.Join([]string{
				`{"model":"qwen3.5:4b","message":{"role":"assistant","content":"hi"},"done":false}`,
				`{"error":"context length exceeded"}`,
			}, "\n") + "\n",
			wantStreamErr: true,
		},
		{
			name:        "returns error before streaming on 400",
			statusCode:  http.StatusBadRequest,
			ndjson:      `{"error":"bad model"}`,
			wantInitErr: model.ErrInvalidRequest,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/chat" {
					t.Fatalf("path = %q, want /api/chat", r.URL.Path)
				}
				w.WriteHeader(tc.statusCode)
				_, _ = io.WriteString(w, tc.ndjson)
			}))
			defer srv.Close()

			p := NewOllamaProvider(OllamaConfig{
				BaseURL:      srv.URL,
				DefaultModel: "qwen3.5:4b",
				DefaultThink: false,
			})

			ch, err := p.ChatCompletionStream(context.Background(), model.ChatCompletionRequest{
				Model:    "qwen3.5:4b",
				Messages: []model.Message{{Role: "user", Content: "hi"}},
				Stream:   true,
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
			var totalTokens int
			var streamErr error
			var chunkID string

			for ev := range ch {
				if ev.Err != nil {
					streamErr = ev.Err
					continue
				}
				if ev.Chunk == nil {
					continue
				}
				if chunkID == "" {
					chunkID = ev.Chunk.ID
				} else if ev.Chunk.ID != chunkID {
					t.Fatalf("chunk ID changed mid-stream: %q -> %q", chunkID, ev.Chunk.ID)
				}
				if len(ev.Chunk.Choices) > 0 {
					text.WriteString(ev.Chunk.Choices[0].Delta.Content)
					if ev.Chunk.Choices[0].FinishReason != nil {
						finishReason = *ev.Chunk.Choices[0].FinishReason
					}
				}
				if ev.Chunk.Usage != nil {
					totalTokens = ev.Chunk.Usage.TotalTokens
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
			if totalTokens != tc.wantTotalToken {
				t.Fatalf("totalTokens = %d, want %d", totalTokens, tc.wantTotalToken)
			}
		})
	}
}

func TestOllamaProvider_ChatCompletionStream_CancelContext(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprintln(w, `{"model":"qwen3.5:4b","message":{"role":"assistant","content":"one"},"done":false}`)
		if flusher != nil {
			flusher.Flush()
		}
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()

	p := NewOllamaProvider(OllamaConfig{BaseURL: srv.URL, DefaultModel: "qwen3.5:4b"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch, err := p.ChatCompletionStream(ctx, model.ChatCompletionRequest{
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	<-started
	first := <-ch
	if first.Chunk == nil || first.Chunk.Choices[0].Delta.Content != "one" {
		t.Fatalf("unexpected first chunk: %+v", first)
	}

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
