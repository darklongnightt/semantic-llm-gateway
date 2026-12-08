//go:generate go run go.uber.org/mock/mockgen -source=health.go -destination=mocks/mock_health.go -package=mocks

package service

import (
	"context"
	"fmt"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

type IHealthService interface {
	Check(ctx context.Context) error
}

type IHealthRepo interface {
	Ping(ctx context.Context) error
}

type HealthService struct {
	repo IHealthRepo
}

func NewHealthService(repo IHealthRepo) *HealthService {
	return &HealthService{repo: repo}
}

func (s *HealthService) Check(ctx context.Context) error {
	if s.repo == nil {
		return fmt.Errorf("health check: %w", model.ErrServiceUnavailable)
	}
	if err := s.repo.Ping(ctx); err != nil {
		return fmt.Errorf("health check: %w: %w", model.ErrServiceUnavailable, err)
	}
	return nil
}
