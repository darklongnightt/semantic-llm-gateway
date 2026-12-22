package handler

import (
	"log/slog"
	"net/http"

	"github.com/darklongnightt/semantic-llm-gateway/internal/service"
	"github.com/darklongnightt/semantic-llm-gateway/internal/utils"
)

type HealthHandler struct {
	svc    service.IHealthService
	logger *slog.Logger
}

type healthResponse struct {
	Status string `json:"status"`
}

func NewHealthHandler(svc service.IHealthService, logger *slog.Logger) *HealthHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &HealthHandler{
		svc:    svc,
		logger: logger,
	}
}

func (h *HealthHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", h.Healthz)
}

func (h *HealthHandler) Healthz(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		h.logger.ErrorContext(r.Context(), "health service is nil")
		utils.WriteJSON(w, h.logger, http.StatusServiceUnavailable, healthResponse{Status: "unavailable"})
		return
	}
	if err := h.svc.Check(r.Context()); err != nil {
		h.logger.ErrorContext(r.Context(), "health check failed", slog.Any("error", err))
		utils.WriteJSON(w, h.logger, http.StatusServiceUnavailable, healthResponse{Status: "unavailable"})
		return
	}
	utils.WriteJSON(w, h.logger, http.StatusOK, healthResponse{Status: "ok"})
}
