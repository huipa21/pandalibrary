package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/trash"

	"github.com/go-chi/chi/v5"
)

type trashHTTP struct {
	*catalogHTTP
	trash *trash.Service
}

func TrashMount(service *trash.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	h := &trashHTTP{catalogHTTP: &catalogHTTP{logger: logger}, trash: service}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/trash", h.withViewer(h.list))
			secured.With(cookieProtection).Post("/api/v1/trash/restore", h.withViewer(h.apply(true)))
			secured.With(cookieProtection).Delete("/api/v1/trash", h.withViewer(h.apply(false)))
		})
	}
}

func (h *trashHTTP) list(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	filters, search, ok := h.listQuery(w, r)
	if !ok {
		return
	}
	items, err := h.trash.List(r.Context(), viewer, filters, search)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		Items []trash.Item `json:"items"`
	}{items})
}

// listQuery reads `filter` repeated (`?filter=book&filter=format`) plus an optional
// `search`. The legacy single `type=book|file|wordbook|annotation` is folded into
// the same filter list, and the service expands both to canonical item types.
func (h *trashHTTP) listQuery(w http.ResponseWriter, r *http.Request) ([]string, string, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The query string is invalid.")
		return nil, "", false
	}
	for key, entries := range values {
		invalid := len(entries) == 0
		for _, entry := range entries {
			invalid = invalid || entry == ""
		}
		switch key {
		case "filter":
		case "type", "search":
			invalid = invalid || len(entries) != 1
		default:
			invalid = true
		}
		if invalid {
			WriteProblem(w, h.logger, http.StatusBadRequest, "A query parameter is invalid.")
			return nil, "", false
		}
	}
	filters := append([]string{}, values["filter"]...)
	if legacy := values.Get("type"); legacy != "" {
		filters = append(filters, legacy)
	}
	return filters, values.Get("search"), true
}

// trashApplyBody is the request body of both trash mutations. `items` is the
// selection and stays the only member older clients send. The optional `library`
// choice appears exactly when the selection restores books whose library is in
// the trash:
//
//	{"items":[{"id":"101","type":"book"}],"library":{"action":"restore"}}
//	{"items":[{"id":"101","type":"book"}],"library":{"action":"keep","id":3}}
//
// A selection that needs the choice but omits it is rejected with
// 409 {"type":"about:blank","title":"Conflict","status":409,
// "code":"library_choice_required",
// "items":[{"id":"101","type":"book"}]}.
type trashApplyBody struct {
	Items   []trash.Ref         `json:"items"`
	Library *trashLibraryChoice `json:"library"`
}

// trashLibraryChoice is the wire form of trash.LibraryChoice. `id` is the
// destination library and belongs to the keep action only; the service validates
// both members so the CLI and the HTTP layer share one rule.
type trashLibraryChoice struct {
	Action string `json:"action"`
	ID     int64  `json:"id"`
}

func (h *trashHTTP) apply(restore bool) catalogHandler {
	return func(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
		var body trashApplyBody
		if !h.decodeJSON(w, r, &body) {
			return
		}
		choices := []trash.LibraryChoice{}
		if body.Library != nil {
			choices = append(choices, trash.LibraryChoice{Action: body.Library.Action, LibraryID: body.Library.ID})
		}
		if err := h.trash.Apply(r.Context(), viewer, body.Items, restore, choices...); err != nil {
			h.writeError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// writeError maps the trash errors onto problem responses. A selection whose books
// belong to a trashed library carries the restore-choice contract as RFC 9457
// extensions: `code` is "library_choice_required" and `items` repeats the refs
// that need the decision, in request order.
func (h *trashHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var required *trash.LibraryChoiceRequiredError
	if errors.As(err, &required) {
		WriteProblemWith(w, h.logger, http.StatusConflict,
			"The library of the selected books is in the trash: restore the library or move the books.",
			map[string]any{"code": "library_choice_required", "items": required.Items})
		return
	}
	h.catalogHTTP.writeError(w, r, err)
}
