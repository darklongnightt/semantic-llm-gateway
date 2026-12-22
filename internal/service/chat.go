//go:generate go run go.uber.org/mock/mockgen -source=chat.go -destination=mocks/mock_chat.go -package=mocks

package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

type IChatService interface {
	ChatCompletion(ctx context.Context, req model.ChatCompletionRequest) (*model.ChatCompletionResponse, error)
	ChatCompletionStream(ctx context.Context, req model.ChatCompletionRequest) (<-chan model.StreamEvent, error)
}

type ILLMProvider interface {
	ChatCompletion(ctx context.Context, req model.ChatCompletionRequest) (*model.ChatCompletionResponse, error)
	ChatCompletionStream(ctx context.Context, req model.ChatCompletionRequest) (<-chan model.StreamEvent, error)
}

type ChatService struct {
	provider     ILLMProvider
	defaultModel string
}

func NewChatService(provider ILLMProvider, defaultModel string) *ChatService {
	return &ChatService{
		provider:     provider,
		defaultModel: strings.TrimSpace(defaultModel),
	}
}

func (s *ChatService) ChatCompletion(ctx context.Context, req model.ChatCompletionRequest) (*model.ChatCompletionResponse, error) {
	if s.provider == nil {
		return nil, fmt.Errorf("chat completion: %w", model.ErrServiceUnavailable)
	}
	normalized, err := s.normalizeAndValidate(req)
	if err != nil {
		return nil, err
	}
	resp, err := s.provider.ChatCompletion(ctx, normalized)
	if err != nil {
		return nil, fmt.Errorf("chat completion: %w", err)
	}
	return resp, nil
}

func (s *ChatService) ChatCompletionStream(ctx context.Context, req model.ChatCompletionRequest) (<-chan model.StreamEvent, error) {
	if s.provider == nil {
		return nil, fmt.Errorf("chat completion stream: %w", model.ErrServiceUnavailable)
	}
	normalized, err := s.normalizeAndValidate(req)
	if err != nil {
		return nil, err
	}
	ch, err := s.provider.ChatCompletionStream(ctx, normalized)
	if err != nil {
		return nil, fmt.Errorf("chat completion stream: %w", err)
	}
	return ch, nil
}

func (s *ChatService) normalizeAndValidate(req model.ChatCompletionRequest) (model.ChatCompletionRequest, error) {
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		req.Model = s.defaultModel
	}
	if req.Model == "" {
		return model.ChatCompletionRequest{}, fmt.Errorf("%w: model is required", model.ErrInvalidRequest)
	}
	if len(req.Messages) == 0 {
		return model.ChatCompletionRequest{}, fmt.Errorf("%w: messages must not be empty", model.ErrInvalidRequest)
	}
	return req, nil
}
