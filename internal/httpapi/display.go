package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/display"

	"github.com/go-chi/chi/v5"
)

const maxDisplayJSONBytes = 16 << 10

// DisplayMount exposes public display defaults and an administrator-only replacement endpoint.
func DisplayMount(service *display.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &displayHTTP{service: service, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Get("/api/v1/display", handler.get)
		router.Group(func(admin chi.Router) {
			admin.Use(SessionMiddleware(authentication, logger), RequireRole("admin", logger))
			admin.Get("/api/v1/admin/display", handler.get)
			admin.With(cookieProtection).Put("/api/v1/admin/display", handler.put)
		})
	}
}

type displayHTTP struct {
	service *display.Service
	logger  *slog.Logger
}

func (h *displayHTTP) get(w http.ResponseWriter, r *http.Request) {
	settings, err := h.service.Get(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, settings)
}

func (h *displayHTTP) put(w http.ResponseWriter, r *http.Request) {
	reader := http.MaxBytesReader(w, r.Body, maxDisplayJSONBytes)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var settings display.Settings
	if err := decoder.Decode(&settings); err != nil {
		h.writeDecodeError(w, err)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		h.writeDecodeError(w, err)
		return
	}
	updated, err := h.service.Put(r.Context(), settings)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, updated)
}

func (h *displayHTTP) writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "")
		return
	}
	WriteProblem(w, h.logger, http.StatusBadRequest, "The JSON request body is invalid.")
}

func (h *displayHTTP) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write display settings response", "error", err)
	}
}

func (h *displayHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, display.ErrInvalid):
		detail := strings.TrimPrefix(err.Error(), display.ErrInvalid.Error()+": ")
		WriteProblem(w, h.logger, http.StatusBadRequest, detail)
	case errors.Is(err, display.ErrCorrupt):
		h.logger.Error("display settings are corrupt", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
	default:
		h.logger.Error("display settings request failed", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
	}
}
