package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/importer"
)

type importHTTP struct {
	service *importer.Service
	catalog *catalogHTTP
}

// ImportMount registers file attachments for existing books and the import
// history. New uploads go through UploadsMount.
func ImportMount(service *importer.Service, catalogService *catalog.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &importHTTP{service: service, catalog: &catalogHTTP{service: catalogService, logger: logger}}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.With(cookieProtection).Post("/api/v1/books/{id}/files", handler.catalog.withViewer(handler.attachment))
			secured.Get("/api/v1/imports", handler.catalog.withViewer(handler.history))
		})
	}
}

func (h *importHTTP) history(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	values, ok := h.catalog.query(w, r, "limit", "cursor", "q")
	if !ok {
		return
	}
	options, ok := h.catalog.pageOptions(w, values)
	if !ok {
		return
	}
	if options.Limit == 0 {
		options.Limit = 50
	}
	var before int64
	if options.Cursor != "" {
		var err error
		before, err = strconv.ParseInt(options.Cursor, 10, 64)
		if err != nil || before < 1 {
			WriteProblem(w, h.catalog.logger, http.StatusBadRequest, "The import cursor is invalid.")
			return
		}
	}
	page, err := h.service.History(r.Context(), viewer, before, options.Limit, values.Get("q"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, page)
}

// attachment streams one file into an existing book.
func (h *importHTTP) attachment(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	book, err := h.catalog.service.GetBook(r.Context(), viewer, id)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	reader, err := r.MultipartReader()
	if err != nil {
		h.multipartError(w, r, err)
		return
	}
	var staged blobstore.StagedBook
	queued := false
	defer func() {
		if !queued && staged.Token != "" {
			if err := h.service.Discard(staged); err != nil {
				h.catalog.logger.Error("discard upload", "request_id", RequestID(r), "error", err)
			}
		}
	}()
	fileName := ""
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			h.multipartError(w, r, err)
			return
		}
		disposition, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if err != nil || disposition != "form-data" {
			h.multipartError(w, r, catalog.ErrInvalid)
			return
		}
		if params["name"] != "file" || fileName != "" || !importer.ValidFilename(params["filename"]) {
			h.multipartError(w, r, catalog.ErrInvalid)
			return
		}
		fileName = params["filename"]
		staged, err = h.service.Stage(r.Context(), multipartInput{Reader: part})
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		if err := part.Close(); err != nil {
			h.multipartError(w, r, err)
			return
		}
	}
	if fileName == "" {
		h.multipartError(w, r, catalog.ErrInvalid)
		return
	}
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		h.multipartError(w, r, err)
		return
	}
	job, err := h.service.QueueBookUpload(r.Context(), viewer, book.LibraryID, book.ID, fileName, staged)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	queued = true
	h.catalog.writeJSON(w, http.StatusAccepted, map[string]importer.Job{"job": job})
}

type multipartInput struct{ io.Reader }

func (input multipartInput) Read(buffer []byte) (int, error) {
	count, err := input.Reader.Read(buffer)
	if err != nil && !errors.Is(err, io.EOF) {
		err = errors.Join(catalog.ErrInvalid, err)
	}
	return count, err
}

func (h *importHTTP) multipartError(w http.ResponseWriter, r *http.Request, err error) {
	h.writeError(w, r, errors.Join(catalog.ErrInvalid, err))
}

func (h *importHTTP) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if writeQuotaProblem(w, h.catalog.logger, err) {
		return
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		WriteProblem(w, h.catalog.logger, http.StatusRequestEntityTooLarge, "")
	case errors.Is(err, blobstore.ErrEmptyBook), errors.Is(err, catalog.ErrInvalid):
		WriteProblem(w, h.catalog.logger, http.StatusBadRequest, "The multipart upload is invalid.")
	case errors.Is(err, importer.ErrStopped):
		WriteProblem(w, h.catalog.logger, http.StatusServiceUnavailable, "")
	default:
		h.catalog.writeError(w, r, err)
	}
}
