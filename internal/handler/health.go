package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/darklongnightt/semantic-llm-gateway/internal/service"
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
		h.writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unavailable"})
		return
	}
	if err := h.svc.Check(r.Context()); err != nil {
		h.logger.ErrorContext(r.Context(), "health check failed", slog.Any("error", err))
		h.writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unavailable"})
		return
	}
	h.writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}

func (h *HealthHandler) writeJSON(w http.ResponseWriter, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		h.logger.Error("marshal health response", slog.Any("error", err))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(append(body, '\n')); err != nil {
		h.logger.Error("write health response", slog.Any("error", err))
	}
}
