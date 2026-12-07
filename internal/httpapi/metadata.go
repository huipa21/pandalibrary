package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/covers"
	"pandalibrary/internal/metadata"

	"github.com/go-chi/chi/v5"
)

type metadataHTTP struct {
	service *metadata.Service
	common  *catalogHTTP
}

// MetadataMount registers administrator-only configuration and explicit merge routes.
func MetadataMount(service *metadata.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	h := &metadataHTTP{service: service, common: &catalogHTTP{logger: logger}}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(admin chi.Router) {
			admin.Use(SessionMiddleware(authentication, logger))
			admin.Use(RequireRole("admin", logger))
			admin.Get("/api/v1/admin/metadata/providers", h.common.withViewer(h.list))
			admin.With(cookieProtection).Post("/api/v1/admin/metadata/providers", h.common.withViewer(h.create))
			admin.With(cookieProtection).Patch("/api/v1/admin/metadata/providers/{provider}", h.common.withViewer(h.update))
			admin.With(cookieProtection).Delete("/api/v1/admin/metadata/providers/{provider}", h.common.withViewer(h.remove))
			admin.With(cookieProtection).Get("/api/v1/admin/metadata/settings", h.common.withViewer(h.settings))
			admin.With(cookieProtection).Put("/api/v1/admin/metadata/settings", h.common.withViewer(h.updateSettings))
			// "/providers/check" has fewer segments than "/providers/{provider}/check",
			// so chi keeps these static and parametric branches separate.
			admin.With(cookieProtection).Post("/api/v1/admin/metadata/providers/check", h.common.withViewer(h.checkAll))
			admin.With(cookieProtection).Post("/api/v1/admin/metadata/providers/{provider}/check", h.common.withViewer(h.checkProvider))
			admin.With(cookieProtection).Post("/api/v1/books/{id}/metadata/candidates", h.common.withViewer(h.lookup))
			admin.With(cookieProtection).Post("/api/v1/books/{id}/metadata/apply", h.common.withViewer(h.apply))
			admin.With(cookieProtection).Post("/api/v1/books/{id}/metadata/cover", h.common.withViewer(h.cover))
		})
	}
}

func (h *metadataHTTP) list(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	result, err := h.service.ListProviders(r.Context(), viewer)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	// The builtin catalog lets administrators add a provider back after removing it.
	h.common.writeJSON(w, http.StatusOK, map[string]any{"providers": result, "catalog": metadata.BuiltinProviders()})
}

func (h *metadataHTTP) create(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var input metadata.ProviderCreate
	if !h.common.decodeJSON(w, r, &input) {
		return
	}
	result, err := h.service.CreateProvider(r.Context(), viewer, input)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusCreated, map[string]metadata.ProviderSettings{"provider": result})
}

func (h *metadataHTTP) remove(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	if err := h.service.DeleteProvider(r.Context(), viewer, chi.URLParam(r, "provider")); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *metadataHTTP) update(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var patch metadata.ProviderPatch
	if !h.common.decodeJSON(w, r, &patch) {
		return
	}
	result, err := h.service.UpdateProvider(r.Context(), viewer, chi.URLParam(r, "provider"), patch)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, map[string]metadata.ProviderSettings{"provider": result})
}

func (h *metadataHTTP) lookup(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.common.pathID(w, r, "id")
	if !ok {
		return
	}
	// An optional JSON body supplies an administrator search; no API destination is accepted.
	if r.URL.RawQuery != "" {
		WriteProblem(w, h.common.logger, http.StatusBadRequest, "Candidate lookup does not accept URL query parameters.")
		return
	}
	var custom *metadata.Query
	if r.ContentLength != 0 {
		var query metadata.Query
		if !h.common.decodeJSON(w, r, &query) {
			return
		}
		custom = &query
	}
	result, err := h.service.LookupWith(r.Context(), viewer, id, custom)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, result)
}

func (h *metadataHTTP) apply(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.common.pathID(w, r, "id")
	if !ok {
		return
	}
	var request metadata.ApplyRequest
	if !h.common.decodeJSON(w, r, &request) {
		return
	}
	result, err := h.service.Apply(r.Context(), viewer, id, request)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, map[string]catalog.Book{"book": result})
}

func (h *metadataHTTP) cover(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.common.pathID(w, r, "id")
	if !ok {
		return
	}
	var request metadata.CoverRequest
	if !h.common.decodeJSON(w, r, &request) {
		return
	}
	result, err := h.service.Cover(r.Context(), viewer, id, request)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(result.FullJPEG); err != nil {
		h.common.logger.Error("write metadata cover response", "error", err)
	}
}

// settings returns the effective administrator-tunable metadata settings.
func (h *metadataHTTP) settings(w http.ResponseWriter, r *http.Request, _ catalog.Viewer) {
	result, err := h.service.Settings(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, map[string]metadata.MetadataSettings{"settings": result})
}

// updateSettings accepts the settings object itself, not a wrapper envelope.
func (h *metadataHTTP) updateSettings(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var settings metadata.MetadataSettings
	if !h.common.decodeJSON(w, r, &settings) {
		return
	}
	result, err := h.service.UpdateSettings(r.Context(), viewer, settings)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, map[string]metadata.MetadataSettings{"settings": result})
}

// checkAll probes the requested providers. An absent body or an empty
// "providers" array selects every builtin provider.
func (h *metadataHTTP) checkAll(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var body struct {
		Providers []string `json:"providers"`
	}
	if r.ContentLength != 0 && !h.common.decodeJSON(w, r, &body) {
		return
	}
	report, err := h.service.CheckAll(r.Context(), viewer, body.Providers)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, map[string]metadata.CheckReport{"report": report})
}

// checkProvider probes a single named provider.
func (h *metadataHTTP) checkProvider(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	check, err := h.service.CheckProvider(r.Context(), viewer, chi.URLParam(r, "provider"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.common.writeJSON(w, http.StatusOK, map[string]metadata.SourceCheck{"check": check})
}

func (h *metadataHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	// Expose the sanitized fine-grained failure code as an RFC 9457 extension
	// member. The underlying upstream error is never logged or returned: it may
	// carry provider credentials or internal hostnames.
	code := metadata.ErrorCode(err)
	extensions := map[string]any{"code": code}
	// Cover failures arrive as failure(code) errors that wrap no sentinel, so
	// classify them by code to keep their original client-facing statuses.
	// Every other cover_* code stays in the 502 gateway branch below.
	switch {
	case errors.Is(err, metadata.ErrInvalid), errors.Is(err, covers.ErrInvalidImage),
		code == "cover_url_unsafe", code == "cover_decode_failed":
		WriteProblemWith(w, h.common.logger, http.StatusBadRequest, "The metadata request or provider cover is invalid.", extensions)
	// A candidate with no upstream cover URL is a missing resource, not a
	// gateway failure. downloadCover reports it as the granular
	// "cover_url_missing" code without wrapping ErrNotFound, so classify that
	// code explicitly and keep the existing empty-detail, no-log 404 semantics.
	case errors.Is(err, metadata.ErrNotFound), code == "cover_url_missing":
		WriteProblemWith(w, h.common.logger, http.StatusNotFound, "", extensions)
	case errors.Is(err, metadata.ErrExists):
		WriteProblemWith(w, h.common.logger, http.StatusConflict, "This metadata provider is already configured.", extensions)
	case errors.Is(err, metadata.ErrConflict):
		WriteProblemWith(w, h.common.logger, http.StatusConflict, "The candidate expired or changed. Look up candidates again.", extensions)
	case errors.Is(err, covers.ErrImageTooLarge), code == "cover_too_large":
		WriteProblemWith(w, h.common.logger, http.StatusRequestEntityTooLarge, "", extensions)
	default:
		// Metadata failures may involve credentials; do not log raw upstream errors.
		if !errors.Is(err, catalog.ErrInvalid) && !errors.Is(err, catalog.ErrNotFound) &&
			!errors.Is(err, catalog.ErrForbidden) && !errors.Is(err, catalog.ErrTooLarge) {
			h.common.logger.Error("metadata request failed", "request_id", RequestID(r))
			WriteProblemWith(w, h.common.logger, http.StatusBadGateway, "The metadata operation failed.", extensions)
			return
		}
		h.common.writeError(w, r, err)
	}
}
