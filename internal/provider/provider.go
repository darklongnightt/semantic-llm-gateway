package provider

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
)

const (
	maxErrorBodyBytes  = 64 << 10
	maxStreamLineBytes = 1 << 20
)

// Provider abstracts upstream LLM chat completion backends.
type Provider interface {
	ChatCompletion(ctx context.Context, req model.ChatCompletionRequest) (*model.ChatCompletionResponse, error)
	ChatCompletionStream(ctx context.Context, req model.ChatCompletionRequest) (<-chan model.StreamEvent, error)
}

// ProviderError aliases model.ProviderError so upstream errors cross layers without leaking provider imports.
type ProviderError = model.ProviderError

func defaultHTTPClient() *http.Client {
	// Avoid setting http.Client.Timeout so long-lived SSE streams are controlled by request context.
	return &http.Client{
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ResponseHeaderTimeout: 60 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		},
	}
}

func validateChatRequest(req model.ChatCompletionRequest, defaultModel string) (string, error) {
	resolvedModel := strings.TrimSpace(req.Model)
	if resolvedModel == "" {
		resolvedModel = strings.TrimSpace(defaultModel)
	}
	if resolvedModel == "" {
		return "", fmt.Errorf("chat completion: %w: model is required", model.ErrInvalidRequest)
	}
	if len(req.Messages) == 0 {
		return "", fmt.Errorf("chat completion: %w: messages must not be empty", model.ErrInvalidRequest)
	}
	return resolvedModel, nil
}

func doJSONPost(
	ctx context.Context,
	client *http.Client,
	providerName string,
	endpoint string,
	apiKey string,
	accept string,
	payload any,
) (*http.Response, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%s marshal request: %w", providerName, err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("%s build request: %w", providerName, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if accept != "" {
		httpReq.Header.Set("Accept", accept)
	}
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s request: %w", providerName, err)
		}
		return nil, fmt.Errorf("%s request: %w: %w", providerName, model.ErrProviderUnavailable, err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		_ = resp.Body.Close()
		return nil, mapHTTPStatusToError(providerName, resp.StatusCode, errBody)
	}

	return resp, nil
}

type openAIErrorEnvelope struct {
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error"`
}

type ollamaErrorEnvelope struct {
	Error string `json:"error"`
}

func mapHTTPStatusToError(providerName string, statusCode int, body []byte) error {
	msg, errType, code := parseUpstreamErrorBody(body)
	if msg == "" {
		msg = http.StatusText(statusCode)
	}

	var sentinel error
	switch statusCode {
	case http.StatusUnauthorized:
		sentinel = model.ErrUnauthorized
	case http.StatusForbidden:
		sentinel = model.ErrForbidden
	case http.StatusTooManyRequests:
		sentinel = model.ErrRateLimited
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		sentinel = model.ErrInvalidRequest
	default:
		sentinel = model.ErrProviderUnavailable
	}

	return &ProviderError{
		Provider:   providerName,
		StatusCode: statusCode,
		Message:    msg,
		Type:       errType,
		Code:       code,
		Err:        sentinel,
	}
}

func parseUpstreamErrorBody(body []byte) (msg, errType, code string) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return "", "", ""
	}

	var oaiErr openAIErrorEnvelope
	if err := json.Unmarshal(trimmed, &oaiErr); err == nil && oaiErr.Error != nil && oaiErr.Error.Message != "" {
		var codeStr string
		if oaiErr.Error.Code != nil {
			codeStr = fmt.Sprint(oaiErr.Error.Code)
		}
		return oaiErr.Error.Message, oaiErr.Error.Type, codeStr
	}

	var olErr ollamaErrorEnvelope
	if err := json.Unmarshal(trimmed, &olErr); err == nil && olErr.Error != "" {
		return olErr.Error, "upstream_error", ""
	}

	return string(trimmed), "", ""
}

func newCompletionID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	}
	return "chatcmpl-" + hex.EncodeToString(b[:])
}
