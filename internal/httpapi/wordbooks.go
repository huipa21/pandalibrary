package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/wordbooks"
	"pandalibrary/internal/words"

	"github.com/go-chi/chi/v5"
)

type WordHistory interface {
	Record(context.Context, catalog.Viewer, int64, words.CaptureInput) (words.LookupOutput, error)
}

type wordbookHTTP struct {
	*catalogHTTP
	wordbooks *wordbooks.Service
	history   WordHistory
}

func WordbookMount(service *wordbooks.Service, history WordHistory, authentication *auth.Service, logger *slog.Logger) Mount {
	h := &wordbookHTTP{catalogHTTP: &catalogHTTP{logger: logger}, wordbooks: service, history: history}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/wordbooks", h.withViewer(h.list))
			secured.Get("/api/v1/wordbooks/{id}/cover", h.withViewer(h.cover))
			secured.Get("/api/v1/wordbooks/{id}/entries", h.withViewer(h.entries))
			secured.Get("/api/v1/wordbooks/{id}/export", h.withViewer(h.export))
			secured.With(cookieProtection).Post("/api/v1/wordbooks", h.withViewer(h.create))
			secured.With(cookieProtection).Patch("/api/v1/wordbooks/{id}", h.withViewer(h.patchBook))
			secured.With(cookieProtection).Delete("/api/v1/wordbooks/{id}", h.withViewer(h.deleteBook))
			secured.With(cookieProtection).Post("/api/v1/wordbooks/entries", h.withViewer(h.capture))
			secured.With(cookieProtection).Patch("/api/v1/wordbooks/{id}/entries/{entryID}", h.withViewer(h.patchEntry))
			secured.With(cookieProtection).Delete("/api/v1/wordbooks/{id}/entries/{entryID}", h.withViewer(h.deleteEntry))
			secured.With(cookieProtection).Post("/api/v1/wordbooks/{id}/import", h.withViewer(h.importEntries))
		})
	}
}

func (h *wordbookHTTP) deleteBook(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var input struct {
		MergeIntoID *int64 `json:"merge_into_id"`
	}
	body := bufio.NewReader(r.Body)
	if _, err := body.Peek(1); err != nil && !errors.Is(err, io.EOF) {
		h.writeDecodeError(w, err)
		return
	} else if err == nil {
		r.Body = io.NopCloser(body)
		if !h.decode(w, r, &input, 1<<20) {
			return
		}
	}
	if err := h.wordbooks.DeleteWithMerge(r.Context(), viewer.UserID, id, input.MergeIntoID); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// Decode separately from catalog's smaller body cap so bounded snapshot imports fit.
func (h *wordbookHTTP) decode(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		h.writeDecodeError(w, err)
		return false
	}
	if !utf8.Valid(raw) {
		h.writeDecodeError(w, nil)
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		h.writeDecodeError(w, err)
		return false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		h.writeDecodeError(w, err)
		return false
	}
	for _, value := range fields {
		if string(value) == "null" {
			h.writeDecodeError(w, nil)
			return false
		}
	}
	decoder = json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		h.writeDecodeError(w, err)
		return false
	}
	return true
}

func (h *wordbookHTTP) respond(w http.ResponseWriter, r *http.Request, status int, value any, err error) {
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, status, value)
}

func (h *wordbookHTTP) list(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	if _, ok := h.query(w, r); !ok {
		return
	}
	result, err := h.wordbooks.List(r.Context(), viewer.UserID)
	h.respond(w, r, http.StatusOK, map[string]any{"wordbooks": result}, err)
}

func (h *wordbookHTTP) create(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var input wordbooks.BookCreate
	if !h.decode(w, r, &input, 1<<20) {
		return
	}
	result, err := h.wordbooks.CreateWithDescription(r.Context(), viewer.UserID, input)
	h.respond(w, r, http.StatusCreated, result, err)
}

func (h *wordbookHTTP) patchBook(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var input wordbooks.BookPatch
	if !h.decode(w, r, &input, 1<<20) {
		return
	}
	result, err := h.wordbooks.PatchBook(r.Context(), viewer.UserID, id, input)
	h.respond(w, r, http.StatusOK, result, err)
}

// cover serves the stored wordbook image, which the trash listing references by
// URL instead of inlining the data URL into every affected item.
func (h *wordbookHTTP) cover(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	image, err := h.wordbooks.CoverImage(r.Context(), viewer.UserID, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Add("Vary", "Cookie")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(image); err != nil { // #nosec G705 -- forced image/jpeg with nosniff; bytes are validated JPEG when stored
		h.logger.Warn("write wordbook cover", "request_id", RequestID(r), "error", err)
	}
}

func (h *wordbookHTTP) entries(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	if _, ok := h.query(w, r); !ok {
		return
	}
	result, err := h.wordbooks.Export(r.Context(), viewer.UserID, id)
	h.respond(w, r, http.StatusOK, map[string]any{"entries": result.Entries}, err)
}

func (h *wordbookHTTP) export(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	if _, ok := h.query(w, r); !ok {
		return
	}
	result, err := h.wordbooks.Export(r.Context(), viewer.UserID, id)
	h.respond(w, r, http.StatusOK, result, err)
}

func (h *wordbookHTTP) capture(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var input wordbooks.Capture
	if !h.decode(w, r, &input, 1<<20) {
		return
	}
	result, err := h.wordbooks.Capture(r.Context(), viewer, input)
	if err == nil {
		h.recordHistory(r, viewer, result)
	}
	h.respond(w, r, http.StatusCreated, result, err)
}

// A saved lexical capture is also a Words entry. History is best-effort so a
// history failure never rolls back or rejects the wordbook save that succeeded.
func (h *wordbookHTTP) recordHistory(r *http.Request, viewer catalog.Viewer, entry wordbooks.Entry) {
	if h.history == nil || entry.Source.BookID == nil || entry.Kind != "word" && entry.Kind != "phrase" {
		return
	}
	_, err := h.history.Record(r.Context(), viewer, *entry.Source.BookID, words.CaptureInput{
		Text: entry.Text,
		Kind: entry.Kind,
		Source: words.LookupSource{
			BookFileID: entry.Source.BookFileID,
			Locator:    entry.Source.Locator,
			Fraction:   entry.Source.Fraction,
			Chapter:    entry.Source.Chapter,
		},
		Entries: entry.DictionaryEntries,
	})
	if err != nil {
		h.logger.Warn("record wordbook capture in word history", "book_id", *entry.Source.BookID, "error", err)
	}
}

func (h *wordbookHTTP) patchEntry(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	entryID, ok := h.pathID(w, r, "entryID")
	if !ok {
		return
	}
	var input wordbooks.EntryPatch
	if !h.decode(w, r, &input, 1<<20) {
		return
	}
	result, err := h.wordbooks.PatchEntry(r.Context(), viewer.UserID, id, entryID, input)
	h.respond(w, r, http.StatusOK, result, err)
}

func (h *wordbookHTTP) deleteEntry(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	entryID, ok := h.pathID(w, r, "entryID")
	if !ok {
		return
	}
	if err := h.wordbooks.DeleteEntry(r.Context(), viewer.UserID, id, entryID); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *wordbookHTTP) importEntries(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.pathID(w, r, "id")
	if !ok {
		return
	}
	var input wordbooks.Export
	if !h.decode(w, r, &input, 16<<20) {
		return
	}
	count, err := h.wordbooks.Import(r.Context(), viewer.UserID, id, input)
	h.respond(w, r, http.StatusOK, map[string]int{"imported": count}, err)
}
