package utils

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

func TestDecodeJSON(t *testing.T) {
	type sample struct {
		Name string `json:"name"`
	}

	tests := []struct {
		name     string
		body     string
		maxBytes int64
		wantName string
		wantErr  bool
	}{
		{
			name:     "decodes valid single JSON object",
			body:     `{"name":"gateway"}`,
			maxBytes: 1024,
			wantName: "gateway",
		},
		{
			name:     "rejects trailing JSON tokens",
			body:     `{"name":"a"}{"name":"b"}`,
			maxBytes: 1024,
			wantErr:  true,
		},
		{
			name:     "rejects malformed JSON",
			body:     `{"name":`,
			maxBytes: 1024,
			wantErr:  true,
		},
		{
			name:     "rejects body exceeding maxBytes",
			body:     `{"name":"toolongpayload"}`,
			maxBytes: 8,
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()

			got, err := DecodeJSON[sample](rec, req, tc.maxBytes)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Name != tc.wantName {
				t.Fatalf("Name = %q, want %q", got.Name, tc.wantName)
			}
		})
	}
}

func TestWriteJSON(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		payload    any
		wantStatus int
		wantCT     string
	}{
		{
			name:       "writes marshaled JSON with status",
			status:     http.StatusCreated,
			payload:    map[string]string{"status": "ok"},
			wantStatus: http.StatusCreated,
			wantCT:     "application/json",
		},
		{
			name:       "returns 500 when payload cannot marshal",
			status:     http.StatusOK,
			payload:    make(chan int),
			wantStatus: http.StatusInternalServerError,
			wantCT:     "text/plain; charset=utf-8",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))

			WriteJSON(rec, logger, tc.status, tc.payload)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if gotCT := rec.Header().Get("Content-Type"); gotCT != tc.wantCT {
				t.Fatalf("Content-Type = %q, want %q", gotCT, tc.wantCT)
			}
		})
	}
}

func TestSSEHelpers(t *testing.T) {
	rec := httptest.NewRecorder()
	rc := StartSSE(rec)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	if err := WriteSSEJSON(rec, rc, map[string]string{"msg": "hi"}); err != nil {
		t.Fatalf("WriteSSEJSON error: %v", err)
	}
	WriteSSEDone(rec, rc)

	want := "data: {\"msg\":\"hi\"}\n\ndata: [DONE]\n\n"
	if rec.Body.String() != want {
		t.Fatalf("body = %q, want %q", rec.Body.String(), want)
	}
}

func TestMapHTTPError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantType   string
		wantCode   string
		wantMsg    string
	}{
		{
			name:       "maps ErrInvalidRequest to 400",
			err:        fmt.Errorf("%w: bad input", model.ErrInvalidRequest),
			wantStatus: http.StatusBadRequest,
			wantType:   "invalid_request_error",
			wantMsg:    "invalid request: bad input",
		},
		{
			name:       "maps ErrUnauthorized to 401",
			err:        model.ErrUnauthorized,
			wantStatus: http.StatusUnauthorized,
			wantType:   "authentication_error",
		},
		{
			name:       "maps ErrForbidden to 403",
			err:        model.ErrForbidden,
			wantStatus: http.StatusForbidden,
			wantType:   "permission_error",
		},
		{
			name: "maps ProviderError with ErrRateLimited to 429 and preserves metadata",
			err: &model.ProviderError{
				Provider:   "groq",
				StatusCode: http.StatusTooManyRequests,
				Message:    "slow down",
				Code:       "rate_limit",
				Err:        model.ErrRateLimited,
			},
			wantStatus: http.StatusTooManyRequests,
			wantType:   "rate_limit_error",
			wantCode:   "rate_limit",
			wantMsg:    "slow down",
		},
		{
			name:       "maps ErrServiceUnavailable to 503",
			err:        model.ErrServiceUnavailable,
			wantStatus: http.StatusServiceUnavailable,
			wantType:   "service_unavailable",
		},
		{
			name:       "maps context.DeadlineExceeded to 504",
			err:        context.DeadlineExceeded,
			wantStatus: http.StatusGatewayTimeout,
			wantType:   "timeout_error",
		},
		{
			name:       "defaults unknown errors to 502 upstream_error",
			err:        errors.New("boom"),
			wantStatus: http.StatusBadGateway,
			wantType:   "upstream_error",
			wantMsg:    "boom",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, detail := MapHTTPError(tc.err)
			if status != tc.wantStatus {
				t.Fatalf("status = %d, want %d", status, tc.wantStatus)
			}
			if detail.Type != tc.wantType {
				t.Fatalf("type = %q, want %q", detail.Type, tc.wantType)
			}
			if tc.wantCode != "" && detail.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", detail.Code, tc.wantCode)
			}
			if tc.wantMsg != "" && detail.Message != tc.wantMsg {
				t.Fatalf("message = %q, want %q", detail.Message, tc.wantMsg)
			}
			if _, err := json.Marshal(detail); err != nil {
				t.Fatalf("marshal detail: %v", err)
			}
		})
	}
}
