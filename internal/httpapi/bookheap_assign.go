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

// BookheapAssignMount exposes bulk assignment of heap items to a public library
// and shelves. The service enforces uploader ownership and per-library roles.
func BookheapAssignMount(service *bookheap.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &bookheapHTTP{service: service, catalog: &catalogHTTP{logger: logger}}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.With(cookieProtection).Post("/api/v1/admin/bookheap/assign", handler.catalog.withViewer(handler.assign))
		})
	}
}

func (h *bookheapHTTP) assign(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var body struct {
		IDs        []int64 `json:"ids"`
		LibraryID  int64   `json:"library_id"`
		ShelfIDs   []int64 `json:"shelf_ids"`
		Visibility string  `json:"visibility"`
	}
	if !h.catalog.decodeJSON(w, r, &body) {
		return
	}
	if body.Visibility != "" && body.Visibility != "public" && body.Visibility != "private" {
		WriteProblemWith(w, h.catalog.logger, http.StatusBadRequest, "visibility must be public or private", nil)
		return
	}
	results, err := h.service.Assign(r.Context(), viewer, bookheap.ScopePublic, body.IDs, body.LibraryID, body.ShelfIDs, body.Visibility)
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
