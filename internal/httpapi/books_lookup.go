package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/db/sqlc"
	"pandalibrary/internal/reading"

	"github.com/go-chi/chi/v5"
)

const (
	maxMatchQueryRunes = 256
	matchResultLimit   = 20
)

type booksLookupHTTP struct {
	reader  *sql.DB
	reading *reading.Service
	logger  *slog.Logger
}

// BooksLookupMount registers content-hash identity resolution for local-first reading.
func BooksLookupMount(reader *sql.DB, readingService *reading.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &booksLookupHTTP{reader: reader, reading: readingService, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/books/by-hash/{sha256}", handler.byHash)
			secured.Get("/api/books/by-hash/{sha256}", handler.byHash)
			secured.Get("/api/v1/books/match", handler.match)
			secured.Get("/api/books/match", handler.match)
		})
	}
}

type booksLookupProgress struct {
	Percentage float64         `json:"percentage"`
	Locator    json.RawMessage `json:"locator"`
	Device     string          `json:"device"`
	DeviceID   string          `json:"device_id"`
	UpdatedAt  string          `json:"updated_at"`
	Rev        int64           `json:"rev"`
	BookFileID *int64          `json:"book_file_id"`
}

type booksLookupResponse struct {
	BookID                int64                `json:"book_id"`
	BookFileID            int64                `json:"book_file_id"`
	Title                 string               `json:"title"`
	Authors               []string             `json:"authors"`
	Format                string               `json:"format"`
	LibraryID             int64                `json:"library_id"`
	CoverURL              *string              `json:"cover_url"`
	VisibilityCheckPassed bool                 `json:"visibility_check_passed"`
	Progress              *booksLookupProgress `json:"progress"`
}

type booksMatchResult struct {
	BookID   int64             `json:"book_id"`
	Title    string            `json:"title"`
	Authors  []string          `json:"authors"`
	CoverURL *string           `json:"cover_url"`
	Format   string            `json:"format"`
	Library  booksMatchLibrary `json:"library"`
}

type booksMatchLibrary struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Personal bool   `json:"personal"`
}

type booksMatchResponse struct {
	Results []booksMatchResult `json:"results"`
}

func (h *booksLookupHTTP) viewer(w http.ResponseWriter, r *http.Request) (reading.Viewer, bool) {
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return reading.Viewer{}, false
	}
	return reading.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin", PrivateShelfUnlocked: user.PrivateShelfUnlocked,
	}, true
}

func (h *booksLookupHTTP) byHash(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	hash := strings.ToLower(chi.URLParam(r, "sha256"))
	if !blobstore.ValidHash(hash) {
		WriteProblem(w, h.logger, http.StatusNotFound, "")
		return
	}
	row, err := sqlc.New(h.reader).BookBySHA256(r.Context(), sqlc.BookBySHA256Params{
		Sha256: hash, UserID: viewer.UserID, IsAdmin: lookupAdminFlag(viewer),
		IncludeHidden: lookupHiddenFlag(viewer),
	})
	if errors.Is(err, sql.ErrNoRows) {
		// Unknown hashes and invisible books deliberately share the same response.
		WriteProblem(w, h.logger, http.StatusNotFound, "")
		return
	}
	if err != nil {
		h.logger.Error("look up book by hash", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		return
	}
	response := booksLookupResponse{
		BookID: row.BookID, BookFileID: row.BookFileID, Title: row.Title,
		Authors: decodeAuthors(row.AuthorsJson), Format: row.Format, LibraryID: row.LibraryID,
		CoverURL: coverURL(row.BookID, row.CoverSha256), VisibilityCheckPassed: true,
	}
	if h.reading != nil {
		progress, err := h.reading.GetProgress(r.Context(), viewer, row.BookID)
		if err == nil {
			response.Progress = &booksLookupProgress{
				Percentage: progress.Percentage, Locator: progress.Locator, Device: progress.Device,
				DeviceID: progress.DeviceID, UpdatedAt: progress.UpdatedAt.UTC().Format(time.RFC3339Nano),
				Rev: progress.Rev, BookFileID: progress.BookFileID,
			}
		} else if !errors.Is(err, reading.ErrNotFound) {
			h.logger.Error("load progress for book by hash", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
			return
		}
	}
	h.writeJSON(w, http.StatusOK, response)
}

func (h *booksLookupHTTP) match(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.viewer(w, r)
	if !ok {
		return
	}
	values, valid := h.query(w, r, "q")
	if !valid {
		return
	}
	query := strings.TrimSpace(values.Get("q"))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxMatchQueryRunes {
		WriteProblem(w, h.logger, http.StatusBadRequest, "The search query is invalid.")
		return
	}
	response := booksMatchResponse{Results: []booksMatchResult{}}
	if query == "" {
		h.writeJSON(w, http.StatusOK, response)
		return
	}
	rows, err := sqlc.New(h.reader).MatchBooks(r.Context(), sqlc.MatchBooksParams{
		UserID: viewer.UserID, IsAdmin: lookupAdminFlag(viewer),
		IncludeHidden: lookupHiddenFlag(viewer), Pattern: likePattern(query),
	})
	if err != nil {
		h.logger.Error("match books", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		return
	}
	if len(rows) > matchResultLimit {
		rows = rows[:matchResultLimit]
	}
	for _, row := range rows {
		response.Results = append(response.Results, booksMatchResult{
			BookID: row.BookID, Title: row.Title, Authors: decodeAuthors(row.AuthorsJson),
			CoverURL: coverURL(row.BookID, row.CoverSha256), Format: row.Format,
			Library: booksMatchLibrary{ID: row.LibraryID, Name: row.LibraryName, Personal: row.LibraryKind == "personal"},
		})
	}
	h.writeJSON(w, http.StatusOK, response)
}

// query mirrors the strict reading query parser: only known parameters in one copy are accepted.
func (h *booksLookupHTTP) query(w http.ResponseWriter, r *http.Request, allowed ...string) (url.Values, bool) {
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

func (h *booksLookupHTTP) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write books lookup response", "error", err)
	}
}

func lookupAdminFlag(viewer reading.Viewer) int64 {
	if viewer.IsAdmin {
		return 1
	}
	return 0
}

// lookupHiddenFlag includes the viewer's own hidden personal-shelf books only
// while the browser session has unlocked the private shelf.
func lookupHiddenFlag(viewer reading.Viewer) int64 {
	if viewer.PrivateShelfUnlocked {
		return 1
	}
	return 0
}

func decodeAuthors(raw string) []string {
	authors := []string{}
	if err := json.Unmarshal([]byte(raw), &authors); err != nil {
		return []string{}
	}
	return authors
}

func coverURL(bookID int64, hash sql.NullString) *string {
	if !hash.Valid || !blobstore.ValidHash(hash.String) {
		return nil
	}
	url := fmt.Sprintf("/api/v1/books/%d/cover?v=%s", bookID, hash.String)
	return &url
}

func likePattern(query string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(query))
	return "%" + escaped + "%"
}
