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
	"pandalibrary/internal/reading"

	"github.com/go-chi/chi/v5"
)

const maxReadingJSONBytes = 2 << 20

// syncAccountHeader optionally names the user ID a sync request was prepared for.
const syncAccountHeader = "X-PandaLibrary-Account"

type readingHTTP struct {
	service *reading.Service
	logger  *slog.Logger
}

// ReadingMount registers authenticated reading, annotation, and sync endpoints.
func ReadingMount(service *reading.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &readingHTTP{service: service, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/me/books/{id}", handler.getBookState)
			secured.Get("/api/v1/me/book-states", handler.listBookStates)
			secured.Get("/api/v1/me/books/{id}/reading-summary", handler.getReadingSummary)
			secured.Get("/api/v1/me/books/{id}/sessions", handler.listBookSessions)
			secured.With(cookieProtection).Delete("/api/v1/me/books/{id}/sessions/{sessionId}", handler.deleteBookSession)
			secured.Get("/api/v1/me/bookmarks", handler.listBookmarks)
			secured.Get("/api/v1/me/settings", handler.listSettings)
			secured.With(cookieProtection).Post("/api/v1/sync/push", handler.push)
			secured.Get("/api/v1/sync/pull", handler.pull)
			secured.With(cookieProtection).Post("/api/v1/reading/progress", handler.putProgress)
			secured.With(cookieProtection).Post("/api/reading/progress", handler.putProgress)
			secured.Get("/api/v1/reading/progress/{book_id}", handler.getProgress)
			secured.Get("/api/reading/progress/{book_id}", handler.getProgress)
			secured.Get("/api/v1/search/annotations", handler.searchAnnotations)
		})
	}
}

func (h *readingHTTP) getBookState(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	bookID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || bookID < 1 {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The book ID is invalid.")
		return
	}
	result, err := h.service.GetBookState(r.Context(), viewer, bookID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *readingHTTP) listBookStates(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	values, valid := h.query(w, r, "ids")
	if !valid {
		return
	}
	raw, exists := values["ids"]
	if !exists || raw[0] == "" {
		WriteProblem(w, h.logger, http.StatusBadRequest, "At least one book ID is required.")
		return
	}
	parts := strings.Split(raw[0], ",")
	if len(parts) > reading.MaxBookStateIDs {
		WriteProblem(w, h.logger, http.StatusBadRequest,
			"At most "+strconv.Itoa(reading.MaxBookStateIDs)+" book IDs are allowed.")
		return
	}
	ids := make([]int64, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id < 1 || strconv.FormatInt(id, 10) != part {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Book IDs must be positive integers.")
			return
		}
		ids = append(ids, id)
	}
	items, err := h.service.ListBookStates(r.Context(), viewer, ids)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		Items []reading.BookStateItem `json:"items"`
	}{Items: items})
}

func (h *readingHTTP) listBookmarks(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	values, valid := h.query(w, r, "limit", "cursor", "book_id")
	if !valid {
		return
	}
	options := reading.BookmarkPageOptions{Limit: 20}
	if raw, exists := values["limit"]; exists {
		limit, err := strconv.Atoi(raw[0])
		if err != nil || limit < 1 || limit > 100 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The limit must be between 1 and 100.")
			return
		}
		options.Limit = limit
	}
	if raw, exists := values["cursor"]; exists {
		if raw[0] == "" {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The cursor is invalid.")
			return
		}
		options.Cursor = raw[0]
	}
	if raw, exists := values["book_id"]; exists {
		bookID, err := strconv.ParseInt(raw[0], 10, 64)
		if err != nil || bookID < 1 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The book ID is invalid.")
			return
		}
		options.BookID = bookID
	}
	result, err := h.service.ListUserBookmarks(r.Context(), viewer, options)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *readingHTTP) listSettings(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if _, valid := h.query(w, r); !valid {
		return
	}
	settings, err := h.service.ListSettings(r.Context(), viewer)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		Settings []reading.Setting `json:"settings"`
	}{Settings: settings})
}

func (h *readingHTTP) push(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok || !h.expectedAccount(w, r, viewer) {
		return
	}
	var request reading.PushRequest
	if !h.decodeJSON(w, r, &request) {
		return
	}
	result, err := h.service.Push(r.Context(), viewer, request)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *readingHTTP) pull(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok || !h.expectedAccount(w, r, viewer) {
		return
	}
	values, valid := h.query(w, r, "cursor")
	if !valid {
		return
	}
	raw, exists := values["cursor"]
	if !exists || len(raw) != 1 || raw[0] == "" {
		WriteProblem(w, h.logger, http.StatusBadRequest, "A non-negative cursor is required.")
		return
	}
	cursor, err := strconv.ParseInt(raw[0], 10, 64)
	if err != nil || cursor < 0 || strconv.FormatInt(cursor, 10) != raw[0] {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The sync cursor is invalid.")
		return
	}
	result, err := h.service.Pull(r.Context(), viewer, cursor)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, result)
}

func (h *readingHTTP) putProgress(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	var request reading.ProgressInput
	if !h.decodeJSON(w, r, &request) {
		return
	}
	progress, err := h.service.UpsertProgress(r.Context(), viewer, request)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, progress)
}

func (h *readingHTTP) getProgress(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if _, valid := h.query(w, r); !valid {
		return
	}
	raw := chi.URLParam(r, "book_id")
	bookID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || bookID < 1 || strconv.FormatInt(bookID, 10) != raw {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The book ID is invalid.")
		return
	}
	progress, err := h.service.GetProgress(r.Context(), viewer, bookID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, progress)
}

func (h *readingHTTP) searchAnnotations(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	values, valid := h.query(w, r, "q", "kind")
	if !valid {
		return
	}
	query, exists := values["q"]
	if !exists || len(query) != 1 {
		WriteProblem(w, h.logger, http.StatusBadRequest, "One annotation query is required.")
		return
	}
	items, err := h.service.SearchAnnotations(r.Context(), viewer, query[0], values.Get("kind"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		Items []reading.AnnotationResult `json:"items"`
	}{Items: items})
}

func (h *readingHTTP) bookID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := chi.URLParam(r, "id")
	bookID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || bookID < 1 || strconv.FormatInt(bookID, 10) != raw {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The book ID is invalid.")
		return 0, false
	}
	return bookID, true
}

// timezoneParameter returns the requested IANA zone, defaulting to UTC when absent.
func timezoneParameter(values url.Values) string {
	if raw, exists := values["timezone"]; exists {
		return raw[0]
	}
	return "UTC"
}

func (h *readingHTTP) getReadingSummary(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	bookID, ok := h.bookID(w, r)
	if !ok {
		return
	}
	values, valid := h.query(w, r, "timezone")
	if !valid {
		return
	}
	summary, err := h.service.GetReadingSummary(r.Context(), viewer, bookID, timezoneParameter(values))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		Summary reading.ReadingSummary `json:"summary"`
	}{Summary: summary})
}

func (h *readingHTTP) listBookSessions(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	bookID, ok := h.bookID(w, r)
	if !ok {
		return
	}
	values, valid := h.query(w, r, "range", "timezone", "limit", "cursor")
	if !valid {
		return
	}
	rangeName := reading.SessionRangeAll
	if raw, exists := values["range"]; exists {
		switch raw[0] {
		case reading.SessionRangeAll, reading.SessionRange30Days, reading.SessionRange90Days, reading.SessionRangeYear:
			rangeName = raw[0]
		default:
			WriteProblem(w, h.logger, http.StatusBadRequest, "The range must be all, 30d, 90d, or year.")
			return
		}
	}
	limit := 25
	if raw, exists := values["limit"]; exists {
		parsed, err := strconv.Atoi(raw[0])
		if err != nil || parsed < 1 || parsed > 100 || strconv.Itoa(parsed) != raw[0] {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The limit must be between 1 and 100.")
			return
		}
		limit = parsed
	}
	var cursor string
	if raw, exists := values["cursor"]; exists {
		if raw[0] == "" {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The cursor is invalid.")
			return
		}
		cursor = raw[0]
	}
	page, err := h.service.ListBookSessions(r.Context(), viewer, bookID, rangeName, timezoneParameter(values), limit, cursor)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, page)
}

func (h *readingHTTP) deleteBookSession(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	bookID, ok := h.bookID(w, r)
	if !ok {
		return
	}
	if _, valid := h.query(w, r); !valid {
		return
	}
	if err := h.service.DeleteBookSession(r.Context(), viewer, bookID, chi.URLParam(r, "sessionId")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *readingHTTP) viewer(w http.ResponseWriter, r *http.Request) (reading.Viewer, bool) {
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return reading.Viewer{}, false
	}
	return reading.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin", PrivateShelfUnlocked: user.PrivateShelfUnlocked,
	}, true
}

// expectedAccount enforces the optional account header so a client cannot sync
// state queued for one account under another account's session.
func (h *readingHTTP) expectedAccount(w http.ResponseWriter, r *http.Request, viewer reading.Viewer) bool {
	values := r.Header.Values(syncAccountHeader)
	if len(values) == 0 {
		return true
	}
	w.Header().Set("Cache-Control", "no-store")
	if len(values) != 1 {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The account header is invalid.")
		return false
	}
	accountID, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || accountID <= 0 || strconv.FormatInt(accountID, 10) != values[0] {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The account header is invalid.")
		return false
	}
	if accountID != viewer.UserID {
		WriteProblem(w, h.logger, http.StatusConflict, "The signed-in account changed.")
		return false
	}
	return true
}

func (h *readingHTTP) query(w http.ResponseWriter, r *http.Request, allowed ...string) (url.Values, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The query string is invalid.")
		return nil, false
	}
	allowedKeys := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		allowedKeys[key] = struct{}{}
	}
	for key, entries := range values {
		if _, ok := allowedKeys[key]; !ok || len(entries) != 1 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "A query parameter is invalid.")
			return nil, false
		}
	}
	return values, true
}

func (h *readingHTTP) decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	reader := http.MaxBytesReader(w, r.Body, maxReadingJSONBytes)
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

func (h *readingHTTP) writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "")
		return
	}
	WriteProblem(w, h.logger, http.StatusBadRequest, "The JSON request body is invalid.")
}

func (h *readingHTTP) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write reading response", "error", err)
	}
}

func (h *readingHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, reading.ErrInvalid):
		WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid reading request: "))
	case errors.Is(err, reading.ErrNotFound):
		WriteProblem(w, h.logger, http.StatusNotFound, "")
	default:
		h.logger.Error("reading request failed", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
	}
}
