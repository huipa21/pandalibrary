package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
)

// PersonalBookheapMount exposes the viewer's private bookheap: upload, list,
// read, cover, delete and assignment into the personal shelf. Scans remain in
// the shared administrator API and never touch private uploads.
func PersonalBookheapMount(service *bookheap.Service, catalogService *catalog.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &bookheapHTTP{service: service, catalog: &catalogHTTP{service: catalogService, logger: logger}}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.With(cookieProtection).Post("/api/v1/me/private-shelf/heap/files", handler.catalog.withViewer(handler.personalUpload))
			secured.Get("/api/v1/me/private-shelf/heap/items", handler.catalog.withViewer(handler.personalList))
			secured.Get("/api/v1/me/private-shelf/heap/items/{id}", handler.catalog.withViewer(handler.personalGet))
			secured.Get("/api/v1/me/private-shelf/heap/items/{id}/cover", handler.catalog.withViewer(handler.personalCover))
			secured.With(cookieProtection).Post("/api/v1/me/private-shelf/heap/items/delete", handler.catalog.withViewer(handler.personalDelete))
			secured.With(cookieProtection).Post("/api/v1/me/private-shelf/heap/assign", handler.catalog.withViewer(handler.personalAssign))
		})
	}
}

func (h *bookheapHTTP) personalUpload(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	h.uploadScope(w, r, viewer, bookheap.ScopePersonal, true)
}

func (h *bookheapHTTP) personalList(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	values, ok := h.catalog.query(w, r, "status", "q", "limit", "cursor")
	if !ok {
		return
	}
	page, ok := h.catalog.pageOptions(w, values)
	if !ok {
		return
	}
	result, err := h.service.List(r.Context(), viewer, bookheap.ScopePersonal, bookheap.ListOptions{
		Status: values.Get("status"), Query: values.Get("q"), Limit: page.Limit, Cursor: page.Cursor,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, result)
}

func (h *bookheapHTTP) personalGet(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	item, err := h.service.Get(r.Context(), viewer, bookheap.ScopePersonal, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]bookheap.Item{"item": item})
}

func (h *bookheapHTTP) personalCover(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	values, ok := h.catalog.query(w, r, "thumbnail")
	if !ok {
		return
	}
	thumbnail := false
	switch values.Get("thumbnail") {
	case "", "0":
	case "1":
		thumbnail = true
	default:
		WriteProblem(w, h.catalog.logger, http.StatusBadRequest, "The thumbnail parameter must be 0 or 1.")
		return
	}
	content, err := h.service.OpenCover(r.Context(), viewer, bookheap.ScopePersonal, id, thumbnail)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.catalog.serveContent(w, r, content, false)
}

func (h *bookheapHTTP) personalDelete(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if !h.catalog.decodeJSON(w, r, &body) {
		return
	}
	results, err := h.service.Delete(r.Context(), viewer, bookheap.ScopePersonal, body.IDs)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string][]bookheap.DeleteResult{"results": results})
}

func (h *bookheapHTTP) personalAssign(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var body struct {
		IDs      []int64 `json:"ids"`
		ShelfIDs []int64 `json:"shelf_ids"`
	}
	if !h.catalog.decodeJSON(w, r, &body) {
		return
	}
	results, err := h.service.Assign(r.Context(), viewer, bookheap.ScopePersonal, body.IDs, 0, body.ShelfIDs, "")
	var shelf *bookheap.ShelfError
	if errors.As(err, &shelf) {
		w.Header().Set("Cache-Control", "no-store")
		status, detail := http.StatusBadRequest, "The shelf cannot receive assigned books."
		switch {
		case errors.Is(err, catalog.ErrNotFound):
			status, detail = http.StatusNotFound, "The shelf was not found."
		case errors.Is(err, catalog.ErrForbidden):
			detail = "You cannot add books to this shelf."
		case errors.Is(err, catalog.ErrConflict):
			detail = "Automatic shelves cannot receive assigned books."
		}
		WriteProblemWith(w, h.catalog.logger, status, detail, map[string]any{"shelf_id": shelf.ShelfID})
		return
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusAccepted, map[string][]bookheap.AssignResult{"results": results})
}
