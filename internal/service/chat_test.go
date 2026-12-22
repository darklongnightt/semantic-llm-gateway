package service

import (
	"context"
	"errors"
	"testing"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
	"github.com/darklongnightt/semantic-llm-gateway/internal/service/mocks"
	"go.uber.org/mock/gomock"
)

func TestChatService_ChatCompletion(t *testing.T) {
	upstreamErr := errors.New("upstream down")
	sampleReq := model.ChatCompletionRequest{
		Model:    "qwen3.5:4b",
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	}
	sampleResp := &model.ChatCompletionResponse{
		ID:    "chatcmpl-1",
		Model: "qwen3.5:4b",
		Choices: []model.Choice{
			{Index: 0, Message: model.Message{Role: "assistant", Content: "hello"}},
		},
	}

	tests := []struct {
		name         string
		nilProv      bool
		defaultModel string
		req          model.ChatCompletionRequest
		setupMock    func(p *mocks.MockILLMProvider)
		wantResp     *model.ChatCompletionResponse
		wantErr      error
	}{
		{
			name:         "forwards completion response",
			defaultModel: "qwen3.5:4b",
			req:          sampleReq,
			setupMock: func(p *mocks.MockILLMProvider) {
				p.EXPECT().ChatCompletion(gomock.Any(), sampleReq).Return(sampleResp, nil)
			},
			wantResp: sampleResp,
		},
		{
			name:         "applies default model when request model is empty",
			defaultModel: "qwen3.5:4b",
			req: model.ChatCompletionRequest{
				Messages: sampleReq.Messages,
			},
			setupMock: func(p *mocks.MockILLMProvider) {
				p.EXPECT().ChatCompletion(gomock.Any(), sampleReq).Return(sampleResp, nil)
			},
			wantResp: sampleResp,
		},
		{
			name:         "rejects empty model when default is also empty",
			defaultModel: "",
			req: model.ChatCompletionRequest{
				Messages: sampleReq.Messages,
			},
			setupMock: func(_ *mocks.MockILLMProvider) {},
			wantErr:   model.ErrInvalidRequest,
		},
		{
			name:         "rejects empty messages",
			defaultModel: "qwen3.5:4b",
			req: model.ChatCompletionRequest{
				Model: "qwen3.5:4b",
			},
			setupMock: func(_ *mocks.MockILLMProvider) {},
			wantErr:   model.ErrInvalidRequest,
		},
		{
			name:         "wraps provider error",
			defaultModel: "qwen3.5:4b",
			req:          sampleReq,
			setupMock: func(p *mocks.MockILLMProvider) {
				p.EXPECT().ChatCompletion(gomock.Any(), sampleReq).Return(nil, upstreamErr)
			},
			wantErr: upstreamErr,
		},
		{
			name:         "nil provider returns ErrServiceUnavailable",
			nilProv:      true,
			defaultModel: "qwen3.5:4b",
			req:          sampleReq,
			wantErr:      model.ErrServiceUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var svc *ChatService
			if tc.nilProv {
				svc = NewChatService(nil, tc.defaultModel)
			} else {
				ctrl := gomock.NewController(t)
				mockProv := mocks.NewMockILLMProvider(ctrl)
				tc.setupMock(mockProv)
				svc = NewChatService(mockProv, tc.defaultModel)
			}

			resp, err := svc.ChatCompletion(context.Background(), tc.req)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if resp != tc.wantResp {
				t.Fatalf("resp = %+v, want %+v", resp, tc.wantResp)
			}
		})
	}
}

func TestChatService_ChatCompletionStream(t *testing.T) {
	upstreamErr := errors.New("stream init failed")
	sampleReq := model.ChatCompletionRequest{
		Model:    "qwen3.5:4b",
		Messages: []model.Message{{Role: "user", Content: "hi"}},
		Stream:   true,
	}

	tests := []struct {
		name      string
		nilProv   bool
		req       model.ChatCompletionRequest
		setupMock func(p *mocks.MockILLMProvider, ch chan model.StreamEvent)
		wantErr   error
	}{
		{
			name: "forwards stream channel",
			req:  sampleReq,
			setupMock: func(p *mocks.MockILLMProvider, ch chan model.StreamEvent) {
				p.EXPECT().ChatCompletionStream(gomock.Any(), sampleReq).Return(ch, nil)
			},
		},
		{
			name:      "rejects empty messages before calling provider",
			req:       model.ChatCompletionRequest{Model: "qwen3.5:4b", Stream: true},
			setupMock: func(_ *mocks.MockILLMProvider, _ chan model.StreamEvent) {},
			wantErr:   model.ErrInvalidRequest,
		},
		{
			name: "wraps provider stream error",
			req:  sampleReq,
			setupMock: func(p *mocks.MockILLMProvider, _ chan model.StreamEvent) {
				p.EXPECT().ChatCompletionStream(gomock.Any(), sampleReq).Return(nil, upstreamErr)
			},
			wantErr: upstreamErr,
		},
		{
			name:    "nil provider returns ErrServiceUnavailable",
			nilProv: true,
			req:     sampleReq,
			wantErr: model.ErrServiceUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var svc *ChatService
			ch := make(chan model.StreamEvent)
			close(ch)

			if tc.nilProv {
				svc = NewChatService(nil, "qwen3.5:4b")
			} else {
				ctrl := gomock.NewController(t)
				mockProv := mocks.NewMockILLMProvider(ctrl)
				tc.setupMock(mockProv, ch)
				svc = NewChatService(mockProv, "qwen3.5:4b")
			}

			got, err := svc.ChatCompletionStream(context.Background(), tc.req)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != ch {
				t.Fatalf("unexpected stream channel returned")
			}
		})
	}
}
