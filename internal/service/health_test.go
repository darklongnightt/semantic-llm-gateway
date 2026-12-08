package service

import (
	"context"
	"errors"
	"testing"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
	"github.com/darklongnightt/semantic-llm-gateway/internal/service/mocks"
	"go.uber.org/mock/gomock"
)

func TestHealthService_Check(t *testing.T) {
	pingErr := errors.New("connection refused")

	tests := []struct {
		name      string
		nilRepo   bool
		setupMock func(repo *mocks.MockIHealthRepo)
		wantErr   error
	}{
		{
			name: "healthy ping succeeds",
			setupMock: func(repo *mocks.MockIHealthRepo) {
				repo.EXPECT().Ping(gomock.Any()).Return(nil)
			},
		},
		{
			name: "repo error wraps ErrServiceUnavailable and root cause",
			setupMock: func(repo *mocks.MockIHealthRepo) {
				repo.EXPECT().Ping(gomock.Any()).Return(pingErr)
			},
			wantErr: pingErr,
		},
		{
			name:    "nil repo returns ErrServiceUnavailable",
			nilRepo: true,
			wantErr: model.ErrServiceUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)

			var svc *HealthService
			if tc.nilRepo {
				svc = NewHealthService(nil)
			} else {
				mockRepo := mocks.NewMockIHealthRepo(ctrl)
				tc.setupMock(mockRepo)
				svc = NewHealthService(mockRepo)
			}

			err := svc.Check(context.Background())
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("Check() unexpected error: %v", err)
				}
				return
			}

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Check() error = %v, want errors.Is(_, %v)", err, tc.wantErr)
			}
			if !errors.Is(err, model.ErrServiceUnavailable) {
				t.Fatalf("Check() error = %v, want errors.Is(_, ErrServiceUnavailable)", err)
			}
		})
	}
}
