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

// BookCoverMount exposes public book cover defaults and an administrator-only replacement endpoint.
func BookCoverMount(service *display.CoverService, authentication *auth.Service, logger *slog.Logger) Mount {
	// Embed displayHTTP to reuse its writeJSON and writeDecodeError helpers.
	handler := &coverHTTP{
		displayHTTP: displayHTTP{logger: logger},
		service:     service,
	}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Get("/api/v1/book-cover", handler.get)
		router.Group(func(admin chi.Router) {
			admin.Use(SessionMiddleware(authentication, logger), RequireRole("admin", logger))
			admin.Get("/api/v1/admin/book-cover", handler.get)
			admin.With(cookieProtection).Put("/api/v1/admin/book-cover", handler.put)
		})
	}
}

type coverHTTP struct {
	displayHTTP
	service *display.CoverService
}

func (h *coverHTTP) get(w http.ResponseWriter, r *http.Request) {
	settings, err := h.service.Get(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, settings)
}

func (h *coverHTTP) put(w http.ResponseWriter, r *http.Request) {
	reader := http.MaxBytesReader(w, r.Body, maxDisplayJSONBytes)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var settings display.CoverDefaults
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

func (h *coverHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, display.ErrInvalidCoverDefaults):
		detail := strings.TrimPrefix(err.Error(), display.ErrInvalidCoverDefaults.Error()+": ")
		WriteProblem(w, h.logger, http.StatusBadRequest, detail)
	case errors.Is(err, display.ErrCorruptCoverDefaults):
		h.logger.Error("book cover defaults are corrupt", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
	default:
		h.logger.Error("book cover defaults request failed", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
	}
}
