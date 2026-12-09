package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/catalog"

	"github.com/go-chi/chi/v5"
)

const maxCatalogJSONBytes = 2 << 20

type catalogHTTP struct {
	service *catalog.Service
	logger  *slog.Logger
}

type catalogHandler func(http.ResponseWriter, *http.Request, catalog.Viewer)

// CatalogMount registers authenticated catalog and administrator routes.
func CatalogMount(service *catalog.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &catalogHTTP{service: service, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/libraries", handler.withViewer(handler.listLibraries))
			secured.Get("/api/v1/libraries/{id}", handler.withViewer(handler.getLibrary))
			secured.Get("/api/v1/books", handler.withViewer(handler.listBooks))
			secured.Get("/api/v1/books/count", handler.withViewer(handler.countBooks))
			secured.Get("/api/v1/books/{id}", handler.withViewer(handler.getBook))
			secured.With(cookieProtection).Put("/api/v1/books/{id}/visibility", handler.withViewer(handler.setVisibility))
			secured.With(cookieProtection).Patch("/api/v1/books/{id}", handler.withViewer(handler.updateBook))
			secured.With(cookieProtection).Delete("/api/v1/books/{id}", handler.withViewer(handler.deleteBook))
			secured.With(cookieProtection).Delete("/api/v1/books/{id}/files/{fileID}", handler.withViewer(handler.deleteBookFile))
			secured.With(cookieProtection).Put("/api/v1/books/{id}/cover", handler.withViewer(handler.updateCover))
			secured.With(cookieProtection).Put("/api/v1/books/{id}/default-file", handler.withViewer(handler.setDefaultFile))
			secured.With(cookieProtection).Post("/api/v1/books/{id}/move", handler.withViewer(handler.moveBook))
			secured.Get("/api/v1/me/private-shelf", handler.withViewer(handler.privateShelf))
			secured.Get("/api/v1/me/capabilities", handler.withViewer(handler.capabilities))
			secured.With(cookieProtection).Put("/api/v1/books/{id}/hidden", handler.withViewer(handler.setHidden(true)))
			secured.With(cookieProtection).Delete("/api/v1/books/{id}/hidden", handler.withViewer(handler.setHidden(false)))
			secured.Get("/api/v1/books/{id}/files/{fileID}", handler.withViewer(handler.serveBookFile))
			secured.Head("/api/v1/books/{id}/files/{fileID}", handler.withViewer(handler.serveBookFile))
			secured.Get("/api/v1/books/{id}/cover", handler.withViewer(handler.serveCover))
			secured.Head("/api/v1/books/{id}/cover", handler.withViewer(handler.serveCover))
			for _, kind := range []string{"authors", "series", "tags"} {
				secured.Get("/api/v1/"+kind, handler.withViewer(handler.listEntities(kind)))
				secured.Get("/api/v1/"+kind+"/{id}", handler.withViewer(handler.getEntity(kind)))
			}
			// Library owners manage editor and reader memberships on public libraries.
			secured.Get("/api/v1/libraries/{id}/members", handler.withViewer(handler.listAccess))
			secured.With(cookieProtection).Put("/api/v1/libraries/{id}/members/{userID}", handler.withViewer(handler.setAccess))
			secured.With(cookieProtection).Delete("/api/v1/libraries/{id}/members/{userID}", handler.withViewer(handler.removeAccess))
			secured.Group(func(admin chi.Router) {
				admin.Use(RequireRole("admin", logger))
				admin.Get("/api/v1/admin/libraries", handler.withViewer(handler.listLibraries))
				admin.With(cookieProtection).Post("/api/v1/admin/libraries", handler.withViewer(handler.createLibrary))
				admin.With(cookieProtection).Patch("/api/v1/admin/libraries/{id}", handler.withViewer(handler.updateLibrary))
				admin.With(cookieProtection).Delete("/api/v1/admin/libraries/{id}", handler.withViewer(handler.deleteLibrary))
				admin.Get("/api/v1/admin/libraries/{id}/access", handler.withViewer(handler.listAccess))
				admin.With(cookieProtection).Put("/api/v1/admin/libraries/{id}/access/{userID}", handler.withViewer(handler.setAccess))
				admin.With(cookieProtection).Delete("/api/v1/admin/libraries/{id}/access/{userID}", handler.withViewer(handler.removeAccess))
			})
		})
	}
}

func (h *catalogHTTP) withViewer(next catalogHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := ViewerFromRequest(r)
		if !ok {
			h.logger.Error("catalog route has no authenticated viewer", "request_id", RequestID(r))
			WriteProblem(w, h.logger, http.StatusUnauthorized, "")
			return
		}
		next(w, r, catalog.Viewer{
			UserID: user.ID, IsAdmin: user.Role == "admin",
			PrivateShelfUnlocked: user.PrivateShelfUnlocked,
		})
	}
}

func (h *catalogHTTP) listLibraries(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	values, ok := h.query(w, r, "limit", "cursor")
	if !ok {
		return
	}
	page, ok := h.pageOptions(w, values)
	if !ok {
		return
	}
	result, err := h.service.ListLibraries(r.Context(), viewer, page)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *catalogHTTP) getLibrary(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	result, err := h.service.GetLibrary(r.Context(), viewer, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]catalog.Library{"library": result})
}

func (h *catalogHTTP) listBooks(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	values, ok := h.query(w, r, "limit", "cursor", "sort", "library_id", "author_id", "series_id", "tag_id", "include_hidden")
	if !ok {
		return
	}
	page, ok := h.pageOptions(w, values)
	if !ok {
		return
	}
	filters, ok := h.bookFilters(w, values)
	if !ok {
		return
	}
	result, err := h.service.ListBooks(r.Context(), viewer, filters, page)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *catalogHTTP) bookFilters(w http.ResponseWriter, values url.Values) (catalog.BookFilters, bool) {
	var filters catalog.BookFilters
	for _, field := range []struct {
		name string
		dest *int64
	}{
		{"library_id", &filters.LibraryID}, {"author_id", &filters.AuthorID},
		{"series_id", &filters.SeriesID}, {"tag_id", &filters.TagID},
	} {
		if value, present := values[field.name]; present {
			id, err := strconv.ParseInt(value[0], 10, 64)
			if err != nil || id < 1 {
				WriteProblem(w, h.logger, http.StatusBadRequest, "A catalog filter ID is invalid.")
				return catalog.BookFilters{}, false
			}
			*field.dest = id
		}
	}
	if value, present := values["sort"]; present {
		filters.Sort = value[0]
		if filters.Sort == "" {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The sort value is invalid.")
			return catalog.BookFilters{}, false
		}
	}
	includeHidden, ok := parseIncludeHidden(w, h.logger, values)
	if !ok {
		return catalog.BookFilters{}, false
	}
	filters.IncludeHidden = includeHidden
	return filters, true
}

func parseIncludeHidden(w http.ResponseWriter, logger *slog.Logger, values url.Values) (bool, bool) {
	value, present := values["include_hidden"]
	if !present {
		return false, true
	}
	switch value[0] {
	case "1":
		return true, true
	case "0":
		return false, true
	default:
		WriteProblem(w, logger, http.StatusBadRequest, "The include_hidden value is invalid.")
		return false, false
	}
}

func (h *catalogHTTP) countBooks(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	count, err := h.service.CountBooks(r.Context(), viewer)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]int64{"count": count})
}

func (h *catalogHTTP) getBook(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	values, ok := h.query(w, r, "include_hidden")
	if !ok {
		return
	}
	includeHidden, ok := parseIncludeHidden(w, h.logger, values)
	if !ok {
		return
	}
	var result catalog.Book
	var err error
	if includeHidden {
		result, err = h.service.GetBookIncludingHidden(r.Context(), viewer, id)
	} else {
		result, err = h.service.GetBook(r.Context(), viewer, id)
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]catalog.Book{"book": result})
}

func (h *catalogHTTP) privateShelf(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	library, err := h.service.PersonalLibrary(r.Context(), viewer)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{
		"library":  library,
		"unlocked": viewer.PrivateShelfUnlocked,
	})
}

func (h *catalogHTTP) capabilities(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	result, err := h.service.Capabilities(r.Context(), viewer)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *catalogHTTP) moveBook(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		LibraryID int64 `json:"library_id"`
	}
	if !h.decodeJSON(w, r, &body) {
		return
	}
	book, err := h.service.MoveBook(r.Context(), viewer, id, body.LibraryID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]catalog.Book{"book": book})
}

func (h *catalogHTTP) setVisibility(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Visibility string `json:"visibility"`
	}
	if !h.decodeJSON(w, r, &body) {
		return
	}
	book, err := h.service.SetVisibility(r.Context(), viewer, id, body.Visibility)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]catalog.Book{"book": book})
}

func (h *catalogHTTP) setDefaultFile(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		FileID *int64 `json:"file_id"`
	}
	if !h.decodeJSON(w, r, &body) {
		return
	}
	book, err := h.service.SetDefaultFile(r.Context(), viewer, id, body.FileID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]catalog.Book{"book": book})
}

func (h *catalogHTTP) listEntities(kind string) catalogHandler {
	return func(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
		values, ok := h.query(w, r, "limit", "cursor")
		if !ok {
			return
		}
		page, ok := h.pageOptions(w, values)
		if !ok {
			return
		}
		result, err := h.service.ListEntities(r.Context(), viewer, kind, page)
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		h.writeJSON(w, http.StatusOK, result)
	}
}

func (h *catalogHTTP) getEntity(kind string) catalogHandler {
	return func(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
		id, ok := h.pathID(w, r, "id")
		if !ok {
			return
		}
		result, err := h.service.GetEntity(r.Context(), viewer, kind, id)
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		name := map[string]string{"authors": "author", "series": "series", "tags": "tag"}[kind]
		h.writeJSON(w, http.StatusOK, map[string]catalog.Entity{name: result})
	}
}

func (h *catalogHTTP) createLibrary(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var request struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
		Icon string `json:"icon"`
	}
	if !h.decodeJSON(w, r, &request) {
		return
	}
	result, err := h.service.CreateLibrary(r.Context(), viewer, request.Name, request.Slug, request.Icon)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusCreated, map[string]catalog.Library{"library": result})
}

func (h *catalogHTTP) updateLibrary(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var request catalog.LibraryPatch
	if !h.decodeJSON(w, r, &request) {
		return
	}
	result, err := h.service.UpdateLibrary(r.Context(), viewer, id, request)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]catalog.Library{"library": result})
}

func (h *catalogHTTP) deleteLibrary(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	values, ok := h.query(w, r, "destination_library_id")
	if !ok {
		return
	}
	var destinations []int64
	if values.Has("destination_library_id") {
		destination, err := strconv.ParseInt(values.Get("destination_library_id"), 10, 64)
		if err != nil || destination < 1 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Destination library ID must be positive.")
			return
		}
		destinations = append(destinations, destination)
	}
	if err := h.service.DeleteLibrary(r.Context(), viewer, id, destinations...); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *catalogHTTP) listAccess(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	values, ok := h.query(w, r, "limit", "cursor")
	if !ok {
		return
	}
	page, ok := h.pageOptions(w, values)
	if !ok {
		return
	}
	result, err := h.service.ListAccess(r.Context(), viewer, id, page)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *catalogHTTP) setAccess(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	libraryID, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := h.pathID(w, r, "userID")
	if !ok {
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if !h.decodeJSON(w, r, &body) {
		return
	}
	role := catalog.LibraryRole(body.Role)
	if err := h.service.SetMemberRole(r.Context(), viewer, libraryID, userID, role); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]string{"role": string(role)})
}

func (h *catalogHTTP) removeAccess(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	libraryID, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := h.pathID(w, r, "userID")
	if !ok {
		return
	}
	if err := h.service.RemoveAccess(r.Context(), viewer, libraryID, userID); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
}

func (h *catalogHTTP) setHidden(hidden bool) catalogHandler {
	return func(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
		bookID, ok := h.pathID(w, r, "id")
		if !ok {
			return
		}
		if err := h.service.SetHidden(r.Context(), viewer, bookID, hidden); err != nil {
			h.writeError(w, r, err)
			return
		}
		h.writeJSON(w, http.StatusOK, map[string]bool{"hidden": hidden})
	}
}

func (h *catalogHTTP) updateBook(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var request catalog.BookPatch
	if !h.decodeJSON(w, r, &request) {
		return
	}
	result, err := h.service.UpdateBook(r.Context(), viewer, id, request)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]catalog.Book{"book": result})
}

func (h *catalogHTTP) deleteBook(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.service.DeleteBook(r.Context(), viewer, id); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *catalogHTTP) deleteBookFile(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	bookID, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	fileID, ok := h.pathID(w, r, "fileID")
	if !ok {
		return
	}
	if err := h.service.DeleteBookFile(r.Context(), viewer, bookID, fileID); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *catalogHTTP) pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil || id < 1 {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The resource ID is invalid.")
		return 0, false
	}
	return id, true
}

func (h *catalogHTTP) query(w http.ResponseWriter, r *http.Request, allowed ...string) (url.Values, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The query string is invalid.")
		return nil, false
	}
	known := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		known[key] = true
	}
	for key, entries := range values {
		if !known[key] || len(entries) != 1 || entries[0] == "" {
			WriteProblem(w, h.logger, http.StatusBadRequest, "A query parameter is invalid.")
			return nil, false
		}
	}
	return values, true
}

func (h *catalogHTTP) pageOptions(w http.ResponseWriter, values url.Values) (catalog.PageOptions, bool) {
	options := catalog.PageOptions{Cursor: values.Get("cursor")}
	if value := values.Get("limit"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 100 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The page limit must be between 1 and 100.")
			return catalog.PageOptions{}, false
		}
		options.Limit = limit
	}
	return options, true
}

func (h *catalogHTTP) decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	reader := http.MaxBytesReader(w, r.Body, maxCatalogJSONBytes)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		h.writeDecodeError(w, err)
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		h.writeDecodeError(w, err)
		return false
	}
	return true
}

func (h *catalogHTTP) writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "")
		return
	}
	WriteProblem(w, h.logger, http.StatusBadRequest, "The JSON request body is invalid.")
}

func (h *catalogHTTP) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write catalog response", "error", err)
	}
}

func (h *catalogHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if writeQuotaProblem(w, h.logger, err) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, catalog.ErrInvalid):
		WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid request: "))
	case errors.Is(err, catalog.ErrNotFound):
		WriteProblem(w, h.logger, http.StatusNotFound, "")
	case errors.Is(err, catalog.ErrForbidden):
		WriteProblem(w, h.logger, http.StatusForbidden, "")
	case errors.Is(err, catalog.ErrConflict):
		WriteProblem(w, h.logger, http.StatusConflict, strings.TrimPrefix(err.Error(), "conflict: "))
	case errors.Is(err, catalog.ErrTooLarge):
		WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "")
	default:
		h.logger.Error("catalog request failed", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
	}
}
