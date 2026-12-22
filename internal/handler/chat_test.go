package handler

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
	"github.com/darklongnightt/semantic-llm-gateway/internal/service/mocks"
	"go.uber.org/mock/gomock"
)

func TestChatHandler_ChatCompletions_JSON(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		body       string
		nilSvc     bool
		setupMock  func(svc *mocks.MockIChatService)
		wantStatus int
		wantReply  string
		wantErrTyp string
	}{
		{
			name:   "returns 200 JSON response from service",
			method: http.MethodPost,
			body:   `{"messages":[{"role":"user","content":"hello"}]}`,
			setupMock: func(svc *mocks.MockIChatService) {
				svc.EXPECT().ChatCompletion(gomock.Any(), gomock.Any()).Return(&model.ChatCompletionResponse{
					ID:    "chatcmpl-1",
					Model: "qwen3.5:4b",
					Choices: []model.Choice{
						{Index: 0, Message: model.Message{Role: "assistant", Content: "hello back"}},
					},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantReply:  "hello back",
		},
		{
			name:       "rejects GET method",
			method:     http.MethodGet,
			body:       ``,
			setupMock:  func(_ *mocks.MockIChatService) {},
			wantStatus: http.StatusMethodNotAllowed,
		},
		{
			name:       "returns 400 on malformed JSON",
			method:     http.MethodPost,
			body:       `{"messages":`,
			setupMock:  func(_ *mocks.MockIChatService) {},
			wantStatus: http.StatusBadRequest,
			wantErrTyp: "invalid_request_error",
		},
		{
			name:   "maps service ErrInvalidRequest to 400",
			method: http.MethodPost,
			body:   `{"model":"qwen3.5:4b","messages":[]}`,
			setupMock: func(svc *mocks.MockIChatService) {
				svc.EXPECT().ChatCompletion(gomock.Any(), gomock.Any()).Return(nil, model.ErrInvalidRequest)
			},
			wantStatus: http.StatusBadRequest,
			wantErrTyp: "invalid_request_error",
		},
		{
			name:       "returns 503 when service is nil",
			method:     http.MethodPost,
			body:       `{"messages":[{"role":"user","content":"hi"}]}`,
			nilSvc:     true,
			wantStatus: http.StatusServiceUnavailable,
			wantErrTyp: "service_unavailable",
		},
		{
			name:   "maps upstream 429 rate limit to 429",
			method: http.MethodPost,
			body:   `{"messages":[{"role":"user","content":"hi"}]}`,
			setupMock: func(svc *mocks.MockIChatService) {
				svc.EXPECT().ChatCompletion(gomock.Any(), gomock.Any()).Return(nil, &model.ProviderError{
					Provider:   "groq",
					StatusCode: http.StatusTooManyRequests,
					Message:    "slow down",
					Err:        model.ErrRateLimited,
				})
			},
			wantStatus: http.StatusTooManyRequests,
			wantErrTyp: "rate_limit_error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var h *ChatHandler
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			if tc.nilSvc {
				h = NewChatHandler(nil, logger)
			} else {
				ctrl := gomock.NewController(t)
				mockSvc := mocks.NewMockIChatService(ctrl)
				tc.setupMock(mockSvc)
				h = NewChatHandler(mockSvc, logger)
			}

			mux := http.NewServeMux()
			h.RegisterRoutes(mux)

			gwSrv := httptest.NewServer(mux)
			defer gwSrv.Close()

			req, err := http.NewRequest(tc.method, gwSrv.URL+"/v1/chat/completions", strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")

			resp, err := gwSrv.Client().Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tc.wantStatus {
				bodyBytes, _ := io.ReadAll(resp.Body)
				t.Fatalf("status = %d, want %d (body: %s)", resp.StatusCode, tc.wantStatus, bodyBytes)
			}

			if tc.wantReply != "" {
				var got model.ChatCompletionResponse
				if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if len(got.Choices) != 1 || got.Choices[0].Message.Content != tc.wantReply {
					t.Fatalf("choices = %+v, want %q", got.Choices, tc.wantReply)
				}
			}

			if tc.wantErrTyp != "" {
				var gotErr model.ErrorResponse
				if err := json.NewDecoder(resp.Body).Decode(&gotErr); err != nil {
					t.Fatalf("decode error response: %v", err)
				}
				if gotErr.Error.Type != tc.wantErrTyp {
					t.Fatalf("error.type = %q, want %q", gotErr.Error.Type, tc.wantErrTyp)
				}
			}
		})
	}
}

func TestChatHandler_ChatCompletions_SSE(t *testing.T) {
	tests := []struct {
		name       string
		setupMock  func(svc *mocks.MockIChatService)
		wantStatus int
		wantText   string
		wantDone   bool
	}{
		{
			name: "streams chunks incrementally and ends with [DONE]",
			setupMock: func(svc *mocks.MockIChatService) {
				ch := make(chan model.StreamEvent, 3)
				stop := "stop"
				ch <- model.StreamEvent{Chunk: &model.ChatCompletionChunk{
					ID: "cmpl-1", Object: "chat.completion.chunk", Model: "qwen3.5:4b",
					Choices: []model.ChunkChoice{{Index: 0, Delta: model.MessageDelta{Role: "assistant", Content: "Hel"}}},
				}}
				ch <- model.StreamEvent{Chunk: &model.ChatCompletionChunk{
					ID: "cmpl-1", Object: "chat.completion.chunk", Model: "qwen3.5:4b",
					Choices: []model.ChunkChoice{{Index: 0, Delta: model.MessageDelta{Content: "lo!"}}},
				}}
				ch <- model.StreamEvent{Chunk: &model.ChatCompletionChunk{
					ID: "cmpl-1", Object: "chat.completion.chunk", Model: "qwen3.5:4b",
					Choices: []model.ChunkChoice{{Index: 0, Delta: model.MessageDelta{}, FinishReason: &stop}},
				}}
				close(ch)
				svc.EXPECT().ChatCompletionStream(gomock.Any(), gomock.Any()).Return(ch, nil)
			},
			wantStatus: http.StatusOK,
			wantText:   "Hello!",
			wantDone:   true,
		},
		{
			name: "returns 502 JSON when upstream fails before stream starts",
			setupMock: func(svc *mocks.MockIChatService) {
				svc.EXPECT().ChatCompletionStream(gomock.Any(), gomock.Any()).Return(nil, &model.ProviderError{
					Provider:   "ollama",
					StatusCode: http.StatusBadGateway,
					Message:    "upstream down",
					Err:        model.ErrProviderUnavailable,
				})
			},
			wantStatus: http.StatusBadGateway,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockSvc := mocks.NewMockIChatService(ctrl)
			tc.setupMock(mockSvc)

			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			h := NewChatHandler(mockSvc, logger)

			mux := http.NewServeMux()
			h.RegisterRoutes(mux)

			gwSrv := httptest.NewServer(mux)
			defer gwSrv.Close()

			resp, err := gwSrv.Client().Post(
				gwSrv.URL+"/v1/chat/completions",
				"application/json",
				strings.NewReader(`{"stream":true,"messages":[{"role":"user","content":"hi"}]}`),
			)
			if err != nil {
				t.Fatalf("post stream: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}

			if tc.wantStatus != http.StatusOK {
				return
			}

			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
				t.Fatalf("Content-Type = %q, want text/event-stream", ct)
			}

			scanner := bufio.NewScanner(resp.Body)
			var text strings.Builder
			var sawDone bool
			for scanner.Scan() {
				line := scanner.Text()
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				payload := strings.TrimPrefix(line, "data: ")
				if payload == "[DONE]" {
					sawDone = true
					continue
				}
				var chunk model.ChatCompletionChunk
				if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
					t.Fatalf("unmarshal SSE chunk %q: %v", payload, err)
				}
				if len(chunk.Choices) > 0 {
					text.WriteString(chunk.Choices[0].Delta.Content)
				}
			}
			if err := scanner.Err(); err != nil {
				t.Fatalf("scan SSE: %v", err)
			}
			if text.String() != tc.wantText {
				t.Fatalf("streamed text = %q, want %q", text.String(), tc.wantText)
			}
			if sawDone != tc.wantDone {
				t.Fatalf("sawDone = %v, want %v", sawDone, tc.wantDone)
			}
		})
	}
}

func TestChatHandler_ChatCompletions_SSEImmediateFlushAndCancel(t *testing.T) {
	var ctxCanceled atomic.Bool
	streamCh := make(chan model.StreamEvent)

	ctrl := gomock.NewController(t)
	mockSvc := mocks.NewMockIChatService(ctrl)
	mockSvc.EXPECT().ChatCompletionStream(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ model.ChatCompletionRequest) (<-chan model.StreamEvent, error) {
			go func() {
				streamCh <- model.StreamEvent{Chunk: &model.ChatCompletionChunk{
					ID: "cmpl-1", Object: "chat.completion.chunk", Model: "qwen3.5:4b",
					Choices: []model.ChunkChoice{{Index: 0, Delta: model.MessageDelta{Role: "assistant", Content: "first"}}},
				}}
				<-ctx.Done()
				ctxCanceled.Store(true)
				close(streamCh)
			}()
			return streamCh, nil
		},
	)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewChatHandler(mockSvc, logger)

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	gwSrv := httptest.NewServer(mux)
	defer gwSrv.Close()

	reqCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req, err := http.NewRequestWithContext(
		reqCtx,
		http.MethodPost,
		gwSrv.URL+"/v1/chat/completions",
		bytes.NewBufferString(`{"stream":true,"messages":[{"role":"user","content":"hi"}]}`),
	)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	resp, err := gwSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	lineCh := make(chan string, 1)
	go func() {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(line, "data: ") {
				lineCh <- line
				return
			}
		}
	}()

	select {
	case line := <-lineCh:
		if !strings.Contains(line, `"first"`) {
			t.Fatalf("expected first chunk immediately, got %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate first SSE chunk flush")
	}

	cancel()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ctxCanceled.Load() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("service context was not canceled after client disconnect")
}

func TestChatHandler_ChatCompletions_SSEMidStreamError(t *testing.T) {
	streamCh := make(chan model.StreamEvent, 1)
	streamCh <- model.StreamEvent{Err: errors.New("broken stream")}
	close(streamCh)

	ctrl := gomock.NewController(t)
	mockSvc := mocks.NewMockIChatService(ctrl)
	mockSvc.EXPECT().ChatCompletionStream(gomock.Any(), gomock.Any()).Return(streamCh, nil)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewChatHandler(mockSvc, logger)

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	gwSrv := httptest.NewServer(mux)
	defer gwSrv.Close()

	resp, err := gwSrv.Client().Post(
		gwSrv.URL+"/v1/chat/completions",
		"application/json",
		strings.NewReader(`{"stream":true,"messages":[{"role":"user","content":"hi"}]}`),
	)
	if err != nil {
		t.Fatalf("post stream: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !strings.Contains(string(body), `"error"`) || !strings.Contains(string(body), `data: [DONE]`) {
		t.Fatalf("expected SSE error event followed by [DONE], got %q", string(body))
	}
}
