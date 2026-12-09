package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/storage"

	"github.com/go-chi/chi/v5"
)

const maxStorageJSONBytes = 16 << 10

type storageHTTP struct {
	service *storage.Service
	logger  *slog.Logger
}

// StorageMount registers the private-shelf usage endpoint and the administrator
// storage report and limits settings.
func StorageMount(service *storage.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &storageHTTP{service: service, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/me/private-shelf/storage", handler.getMe)
		})
		router.Group(func(admin chi.Router) {
			admin.Use(SessionMiddleware(authentication, logger), RequireRole("admin", logger))
			admin.Get("/api/v1/admin/storage", handler.getAdmin)
			admin.With(cookieProtection).Put("/api/v1/admin/storage/settings", handler.putSettings)
		})
	}
}

func (h *storageHTTP) getAdmin(w http.ResponseWriter, r *http.Request) {
	report, err := h.service.Report(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	settings, err := h.service.GetLimits(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"report": report, "settings": settings})
}

func (h *storageHTTP) putSettings(w http.ResponseWriter, r *http.Request) {
	reader := http.MaxBytesReader(w, r.Body, maxStorageJSONBytes)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var body storage.Limits
	if err := decoder.Decode(&body); err != nil {
		h.writeDecodeError(w, err)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		h.writeProblem(w, http.StatusBadRequest, "Expected one JSON object.")
		return
	}
	viewer, ok := ViewerFromRequest(r)
	if !ok {
		h.writeProblem(w, http.StatusUnauthorized, "")
		return
	}
	updated, err := h.service.PutLimits(r.Context(), viewer.ID, body)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"settings": updated})
}

func (h *storageHTTP) getMe(w http.ResponseWriter, r *http.Request) {
	viewer, ok := ViewerFromRequest(r)
	if !ok {
		h.writeProblem(w, http.StatusUnauthorized, "")
		return
	}
	usage, err := h.service.UsageForUser(r.Context(), viewer.ID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	limits, err := h.service.GetLimits(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"usage": usage, "limits": limits})
}

func (h *storageHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if writeQuotaProblem(w, h.logger, err) {
		return
	}
	switch {
	case errors.Is(err, storage.ErrInvalidLimits):
		detail := strings.TrimPrefix(err.Error(), storage.ErrInvalidLimits.Error()+": ")
		WriteProblem(w, h.logger, http.StatusBadRequest, detail)
	case errors.Is(err, storage.ErrForbidden):
		WriteProblem(w, h.logger, http.StatusForbidden, "")
	default:
		h.logger.Error("storage request failed", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
	}
}

func (h *storageHTTP) writeDecodeError(w http.ResponseWriter, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "")
		return
	}
	WriteProblem(w, h.logger, http.StatusBadRequest, "The JSON request body is invalid.")
}

func (h *storageHTTP) writeProblem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Cache-Control", "no-store")
	WriteProblem(w, h.logger, status, detail)
}

func (h *storageHTTP) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write storage response", "error", err)
	}
}
