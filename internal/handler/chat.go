package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/darklongnightt/semantic-llm-gateway/internal/model"
	"github.com/darklongnightt/semantic-llm-gateway/internal/service"
	"github.com/darklongnightt/semantic-llm-gateway/internal/utils"
)

const maxRequestBodyBytes = 4 << 20

// ChatHandler exposes OpenAI-compatible HTTP routes backed by service.IChatService.
type ChatHandler struct {
	svc    service.IChatService
	logger *slog.Logger
}

// NewChatHandler creates a ChatHandler backed by svc.
func NewChatHandler(svc service.IChatService, logger *slog.Logger) *ChatHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &ChatHandler{
		svc:    svc,
		logger: logger,
	}
}

// RegisterRoutes attaches chat completion endpoints onto mux.
func (h *ChatHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/chat/completions", h.ChatCompletions)
}

func (h *ChatHandler) ChatCompletions(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		h.writeError(w, r, fmt.Errorf("%w: chat service is not configured", model.ErrServiceUnavailable))
		return
	}

	req, err := utils.DecodeJSON[model.ChatCompletionRequest](w, r, maxRequestBodyBytes)
	if err != nil {
		h.writeError(w, r, fmt.Errorf("%w: %w", model.ErrInvalidRequest, err))
		return
	}

	if req.Stream {
		h.handleStream(w, r, req)
		return
	}

	resp, err := h.svc.ChatCompletion(r.Context(), req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	utils.WriteJSON(w, h.logger, http.StatusOK, resp)
}

func (h *ChatHandler) handleStream(w http.ResponseWriter, r *http.Request, req model.ChatCompletionRequest) {
	streamCh, err := h.svc.ChatCompletionStream(r.Context(), req)
	if err != nil {
		h.writeError(w, r, err)
		return
	}

	rc := utils.StartSSE(w)
	ctx := r.Context()

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-streamCh:
			if !ok {
				utils.WriteSSEDone(w, rc)
				return
			}
			if ev.Err != nil {
				h.logger.ErrorContext(ctx, "chat completion stream failed", slog.Any("error", ev.Err))
				_, detail := utils.MapHTTPError(ev.Err)
				_ = utils.WriteSSEJSON(w, rc, model.ErrorResponse{Error: detail})
				utils.WriteSSEDone(w, rc)
				return
			}
			if ev.Chunk == nil {
				continue
			}
			if err := utils.WriteSSEJSON(w, rc, ev.Chunk); err != nil {
				h.logger.ErrorContext(ctx, "write stream chunk", slog.Any("error", err))
				return
			}
		}
	}
}

func (h *ChatHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	status, detail := utils.MapHTTPError(err)
	h.logger.WarnContext(r.Context(), "chat request failed",
		slog.Int("status", status),
		slog.String("error_type", detail.Type),
		slog.Any("error", err),
	)
	utils.WriteJSON(w, h.logger, status, model.ErrorResponse{Error: detail})
}
