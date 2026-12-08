package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darklongnightt/semantic-llm-gateway/internal/service/mocks"
	"go.uber.org/mock/gomock"
)

func TestHealthHandler_Healthz(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		nilSvc     bool
		setupMock  func(svc *mocks.MockIHealthService)
		wantStatus int
		wantBody   string
	}{
		{
			name:   "returns 200 ok when healthy",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockIHealthService) {
				svc.EXPECT().Check(gomock.Any()).Return(nil)
			},
			wantStatus: http.StatusOK,
			wantBody:   "ok",
		},
		{
			name:   "returns 503 unavailable when service fails",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockIHealthService) {
				svc.EXPECT().Check(gomock.Any()).Return(errors.New("db down"))
			},
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   "unavailable",
		},
		{
			name:       "returns 503 unavailable when service is nil",
			method:     http.MethodGet,
			nilSvc:     true,
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   "unavailable",
		},
		{
			name:       "rejects non-GET method",
			method:     http.MethodPost,
			setupMock:  func(svc *mocks.MockIHealthService) {},
			wantStatus: http.StatusMethodNotAllowed,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var svc *mocks.MockIHealthService
			if !tc.nilSvc {
				ctrl := gomock.NewController(t)
				svc = mocks.NewMockIHealthService(ctrl)
				tc.setupMock(svc)
			}

			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			var h *HealthHandler
			if tc.nilSvc {
				h = NewHealthHandler(nil, logger)
			} else {
				h = NewHealthHandler(svc, logger)
			}

			mux := http.NewServeMux()
			h.RegisterRoutes(mux)

			req := httptest.NewRequest(tc.method, "/healthz", nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}

			if tc.wantBody == "" {
				return
			}

			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("Content-Type = %q, want %q", ct, "application/json")
			}

			var got healthResponse
			if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if got.Status != tc.wantBody {
				t.Fatalf("status body = %q, want %q", got.Status, tc.wantBody)
			}
		})
	}
}
