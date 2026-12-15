package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/cloud"

	"github.com/go-chi/chi/v5"
)

const maxCloudJSONBytes = 8 << 10

type cloudHTTP struct {
	service *cloud.Service
	logger  *slog.Logger
}

// CloudMount registers the administrator cloud backup status and target switches.
func CloudMount(service *cloud.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &cloudHTTP{service: service, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(admin chi.Router) {
			admin.Use(SessionMiddleware(authentication, logger), RequireRole("admin", logger))
			admin.Get("/api/v1/admin/cloud", handler.get)
			admin.With(cookieProtection).Put("/api/v1/admin/cloud", handler.putTargets)
			admin.With(cookieProtection).Post("/api/v1/admin/cloud/retry", handler.retry)
		})
	}
}

func (h *cloudHTTP) get(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || !h.service.Configured() {
		h.writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	statuses, err := h.service.Statuses(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{
		"enabled":    true,
		"targets":    statuses,
		"policy":     h.service.Policy(),
		"retain":     h.service.SnapshotRetention(),
		"configured": h.service.Targets(),
	})
}

func (h *cloudHTTP) putTargets(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || !h.service.Configured() {
		WriteProblem(w, h.logger, http.StatusNotFound, "Cloud backup is not configured.")
		return
	}
	reader := http.MaxBytesReader(w, r.Body, maxCloudJSONBytes)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var body struct {
		Targets map[string]bool `json:"targets"`
	}
	if err := decoder.Decode(&body); err != nil {
		h.writeDecodeError(w, err)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected one JSON object.")
		return
	}
	if len(body.Targets) == 0 {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Select at least one target.")
		return
	}
	if err := h.service.SetTargets(r.Context(), body.Targets); err != nil {
		if errors.Is(err, cloud.ErrInvalidRef) {
			WriteProblem(w, h.logger, http.StatusBadRequest, "A selected target is not configured.")
			return
		}
		h.writeError(w, r, err)
		return
	}
	statuses, err := h.service.Statuses(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"targets": statuses})
}

func (h *cloudHTTP) retry(w http.ResponseWriter, r *http.Request) {
	if h.service == nil || !h.service.Configured() {
		WriteProblem(w, h.logger, http.StatusNotFound, "Cloud backup is not configured.")
		return
	}
	reader := http.MaxBytesReader(w, r.Body, maxCloudJSONBytes)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var body struct {
		Target string `json:"target"`
	}
	if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		h.writeDecodeError(w, err)
		return
	}
	targets := []string{body.Target}
	if body.Target == "" {
		targets = h.service.Targets()
	}
	for _, target := range targets {
		if err := h.service.RetryFailed(r.Context(), target); err != nil {
			if errors.Is(err, cloud.ErrInvalidRef) {
				WriteProblem(w, h.logger, http.StatusBadRequest, "The target is not configured.")
				return
			}
			h.writeError(w, r, err)
			return
		}
	}
	statuses, err := h.service.Statuses(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"targets": statuses})
}

func (h *cloudHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	h.logger.Error("cloud request failed", "request_id", RequestID(r), "error", err)
	WriteProblem(w, h.logger, http.StatusInternalServerError, "")
}

func (h *cloudHTTP) writeDecodeError(w http.ResponseWriter, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "")
		return
	}
	WriteProblem(w, h.logger, http.StatusBadRequest, "The JSON request body is invalid.")
}

func (h *cloudHTTP) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write cloud response", "error", err)
	}
}
