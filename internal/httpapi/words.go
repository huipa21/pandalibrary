package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/dictionary"
	"pandalibrary/internal/words"

	"github.com/go-chi/chi/v5"
)

// WordsService records dictionary lookups and lists a viewer's per-book history.
type WordsService interface {
	Lookup(context.Context, catalog.Viewer, int64, words.LookupInput) (words.LookupOutput, error)
	List(context.Context, catalog.Viewer, int64, words.ListOptions) (words.Page, error)
	Delete(context.Context, catalog.Viewer, int64, int64) error
}

type wordsHTTP struct {
	*catalogHTTP
	service WordsService
}

// WordsMount registers the per-book dictionary lookup history.
func WordsMount(service WordsService, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &wordsHTTP{catalogHTTP: &catalogHTTP{logger: logger}, service: service}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/books/{id}/words", handler.withViewer(handler.list))
			secured.With(cookieProtection).Post("/api/v1/books/{id}/word-lookups", handler.withViewer(handler.lookup))
			secured.With(cookieProtection).Delete("/api/v1/books/{id}/words/{wordId}", handler.withViewer(handler.delete))
		})
	}
}

func (h *wordsHTTP) list(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	values, ok := h.query(w, r, "limit", "cursor", "q")
	if !ok {
		return
	}
	page, ok := h.pageOptions(w, values)
	if !ok {
		return
	}
	search := strings.TrimSpace(values.Get("q"))
	if utf8.RuneCountInString(search) > 200 {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The search query is too long.")
		return
	}
	result, err := h.service.List(r.Context(), viewer, id, words.ListOptions{PageOptions: page, Query: search})
	if err != nil {
		h.writeWordsError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.writeJSON(w, http.StatusOK, result)
}

func (h *wordsHTTP) lookup(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var input words.LookupInput
	if !h.decodeJSON(w, r, &input) {
		return
	}
	result, err := h.service.Lookup(r.Context(), viewer, id, input)
	if err != nil {
		h.writeWordsError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.writeJSON(w, http.StatusOK, result)
}

func (h *wordsHTTP) delete(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	wordID, ok := h.pathID(w, r, "wordId")
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), viewer, id, wordID); err != nil {
		h.writeWordsError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *wordsHTTP) writeWordsError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, dictionary.ErrInvalid):
		WriteProblem(w, h.logger, http.StatusBadRequest,
			strings.TrimPrefix(err.Error(), dictionary.ErrInvalid.Error()+": "))
	case errors.Is(err, dictionary.ErrUnavailable), errors.Is(err, dictionary.ErrNotConfigured):
		h.logger.Warn("online dictionary unavailable", "request_id", RequestID(r))
		WriteProblem(w, h.logger, http.StatusServiceUnavailable, "The online dictionary is unavailable.")
	default:
		h.catalogHTTP.writeError(w, r, err)
	}
}
