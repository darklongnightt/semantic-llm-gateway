package utils

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

type httpErrorMapping struct {
	target  error
	status  int
	errType string
}

var httpErrorMappings = []httpErrorMapping{
	{target: model.ErrInvalidRequest, status: http.StatusBadRequest, errType: "invalid_request_error"},
	{target: model.ErrUnauthorized, status: http.StatusUnauthorized, errType: "authentication_error"},
	{target: model.ErrForbidden, status: http.StatusForbidden, errType: "permission_error"},
	{target: model.ErrRateLimited, status: http.StatusTooManyRequests, errType: "rate_limit_error"},
	{target: model.ErrServiceUnavailable, status: http.StatusServiceUnavailable, errType: "service_unavailable"},
	{target: context.DeadlineExceeded, status: http.StatusGatewayTimeout, errType: "timeout_error"},
	{target: model.ErrProviderUnavailable, status: http.StatusBadGateway, errType: "upstream_error"},
}

// DecodeJSON reads a single JSON object from r, enforcing maxBytes when positive.
func DecodeJSON[T any](w http.ResponseWriter, r *http.Request, maxBytes int64) (T, error) {
	var zero T
	if maxBytes > 0 {
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	}
	dec := json.NewDecoder(r.Body)

	var out T
	if err := dec.Decode(&out); err != nil {
		return zero, fmt.Errorf("invalid JSON request body: %w", err)
	}

	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return zero, errors.New("request body must contain a single JSON object")
	}

	return out, nil
}

// WriteJSON marshals payload before writing headers so encoding errors never leave partial responses.
func WriteJSON(w http.ResponseWriter, logger *slog.Logger, status int, payload any) {
	if logger == nil {
		logger = slog.Default()
	}
	body, err := json.Marshal(payload)
	if err != nil {
		logger.Error("marshal json response", slog.Any("error", err))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(append(body, '\n')); err != nil {
		logger.Error("write json response", slog.Any("error", err))
	}
}

// StartSSE initializes SSE headers, clears the connection write deadline, and flushes headers.
func StartSSE(w http.ResponseWriter) *http.ResponseController {
	rc := http.NewResponseController(w)
	// Clear per-connection write deadline so long-running SSE streams do not trip http.Server.WriteTimeout.
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	return rc
}

// WriteSSEJSON marshals payload as an SSE data frame and flushes it immediately.
func WriteSSEJSON(w http.ResponseWriter, rc *http.ResponseController, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal sse payload: %w", err)
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
		return fmt.Errorf("write sse payload: %w", err)
	}
	if rc != nil {
		_ = rc.Flush()
	}
	return nil
}

// WriteSSEDone writes the OpenAI terminal SSE sentinel and flushes the stream.
func WriteSSEDone(w http.ResponseWriter, rc *http.ResponseController) {
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	if rc != nil {
		_ = rc.Flush()
	}
}

// MapHTTPError translates domain and upstream errors into an HTTP status and OpenAI ErrorDetail.
func MapHTTPError(err error) (int, model.ErrorDetail) {
	status := http.StatusBadGateway
	errType := "upstream_error"
	code := ""
	msg := err.Error()

	var pe *model.ProviderError
	if errors.As(err, &pe) {
		if pe.Message != "" {
			msg = pe.Message
		}
		if pe.Code != "" {
			code = pe.Code
		}
		if pe.Type != "" {
			errType = pe.Type
		}
	}

	for _, m := range httpErrorMappings {
		if errors.Is(err, m.target) {
			status = m.status
			errType = m.errType
			break
		}
	}

	return status, model.ErrorDetail{
		Message: msg,
		Type:    errType,
		Code:    code,
	}
}
