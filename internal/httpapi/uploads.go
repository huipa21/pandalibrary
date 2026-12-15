package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/uploads"
)

// filePreviewContentSecurityPolicy keeps the global directives and relaxes
// only frame-ancestors for the administrator's same-origin file preview.
var filePreviewContentSecurityPolicy = strings.Replace(contentSecurityPolicy, "frame-ancestors 'none'", "frame-ancestors 'self'", 1)

type uploadsHTTP struct {
	bookheap *bookheap.Service
	uploads  *uploads.Service
	catalog  *catalogHTTP
	logger   *slog.Logger
}

// UploadsMount registers the unified upload entry point, the administrator
// review queue and the upload limit settings.
func UploadsMount(bookheapService *bookheap.Service, uploadsService *uploads.Service, catalogService *catalog.Service,
	authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &uploadsHTTP{
		bookheap: bookheapService,
		uploads:  uploadsService,
		catalog:  &catalogHTTP{service: catalogService, logger: logger},
		logger:   logger,
	}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.With(cookieProtection).Post("/api/v1/uploads", handler.catalog.withViewer(handler.submit))
			secured.With(cookieProtection).Post("/api/v1/uploads/{itemID}/decision", handler.catalog.withViewer(handler.decide))
			secured.With(cookieProtection).Post("/api/v1/uploads/{itemID}/restore", handler.catalog.withViewer(handler.restore))
			secured.Group(func(admin chi.Router) {
				admin.Use(RequireRole("admin", logger))
				admin.Get("/api/v1/admin/uploads/history", handler.catalog.withViewer(handler.history))
				admin.Get("/api/v1/admin/uploads/limits", handler.catalog.withViewer(handler.getLimits))
				admin.With(cookieProtection).Put("/api/v1/admin/uploads/limits", handler.catalog.withViewer(handler.updateLimits))
				admin.Get("/api/v1/admin/uploads/submissions", handler.catalog.withViewer(handler.listSubmissions))
				admin.Get("/api/v1/admin/uploads/submissions/{id}", handler.catalog.withViewer(handler.getSubmission))
				admin.Get("/api/v1/admin/uploads/submissions/{id}/file", handler.catalog.withViewer(handler.submissionFile))
				admin.Head("/api/v1/admin/uploads/submissions/{id}/file", handler.catalog.withViewer(handler.submissionFile))
				admin.Get("/api/v1/admin/uploads/submissions/{id}/cover", handler.catalog.withViewer(handler.submissionCover))
				admin.Head("/api/v1/admin/uploads/submissions/{id}/cover", handler.catalog.withViewer(handler.submissionCover))
				admin.With(cookieProtection).Post("/api/v1/admin/uploads/submissions/{id}/approve", handler.catalog.withViewer(handler.approve))
				admin.With(cookieProtection).Post("/api/v1/admin/uploads/submissions/{id}/reject", handler.catalog.withViewer(handler.reject))
				admin.With(cookieProtection).Delete("/api/v1/admin/uploads/submissions/{id}", handler.catalog.withViewer(handler.deleteSubmission))
				admin.With(cookieProtection).Post("/api/v1/admin/uploads/approve", handler.catalog.withViewer(handler.approveBatch))
			})
		})
	}
}

// submit implements the single upload entry point. The target library decides
// the mode: readers who upload into the public library create a pending
// submission, while administrators and private-shelf owners import immediately.
func (h *uploadsHTTP) submit(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	if err := r.ParseMultipartForm(32 << 20); err != nil { // #nosec G120 -- body already capped by bodyLimitMiddleware/MaxBytesReader; 32 MiB is only the in-memory threshold
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "")
			return
		}
		h.catalog.writeError(w, r, errors.Join(catalog.ErrInvalid, err))
		return
	}
	form := r.MultipartForm
	if form == nil {
		h.catalog.writeError(w, r, catalog.ErrInvalid)
		return
	}
	defer form.RemoveAll()
	// Exactly one file and one library_id, and no unknown fields.
	if len(form.File) != 1 || len(form.File["file"]) != 1 || len(form.Value) != 1 || len(form.Value["library_id"]) != 1 {
		h.catalog.writeError(w, r, catalog.ErrInvalid)
		return
	}
	libraryID, err := strconv.ParseInt(r.FormValue("library_id"), 10, 64)
	if err != nil || libraryID < 1 {
		h.catalog.writeError(w, r, catalog.ErrInvalid)
		return
	}
	library, err := h.catalog.service.GetLibrary(r.Context(), viewer, libraryID)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	scope := bookheap.ScopePublic
	if library.Personal {
		scope = bookheap.ScopePersonal
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		h.catalog.writeError(w, r, errors.Join(catalog.ErrInvalid, err))
		return
	}
	defer file.Close()
	pending, err := h.bookheap.Receive(r.Context(), viewer, scope, header.Filename, file)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	approval := bookheap.ApprovalLegacy
	if scope == bookheap.ScopePublic && !viewer.IsAdmin {
		approval = bookheap.ApprovalPending
	}
	var decision bookheap.Decision
	var notice bookheap.Notice
	item, err := h.bookheap.CommitWith(r.Context(), viewer, scope, pending, bookheap.CommitOptions{
		ApprovalState: approval, TargetLibraryID: libraryID, Decision: &decision, Notice: &notice,
	})
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	// A duplicate or candidate match pauses the upload so the reader can choose
	// between attaching, importing as new or discarding it.
	if decision.Kind != bookheap.DecisionNone {
		h.catalog.writeJSON(w, http.StatusAccepted, map[string]any{"item": item, "decision": decision})
		return
	}
	if approval == bookheap.ApprovalPending {
		user, _ := ViewerFromRequest(r)
		submitter := user.DisplayName
		if submitter == "" {
			submitter = user.Username
		}
		if err := h.uploads.NotifySubmissionPending(r.Context(), item.ID, viewer.UserID, item.Title, submitter); err != nil {
			h.logger.Error("notify pending submission", "request_id", RequestID(r), "error", err)
		}
		h.catalog.writeJSON(w, http.StatusAccepted, map[string]any{"submission": item, "status": bookheap.ApprovalPending})
		return
	}
	results, err := h.bookheap.Assign(r.Context(), viewer, scope, []int64{item.ID}, libraryID, nil, "")
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	if len(results) == 0 || !results[0].OK {
		h.writeAssignFailure(w, r, results)
		return
	}
	payload := map[string]any{"item": item, "import_job_id": results[0].ImportJobID}
	// A cross-library match never pauses the upload; it only annotates it.
	if notice.Kind != "" {
		payload["notice"] = notice
	}
	h.catalog.writeJSON(w, http.StatusAccepted, payload)
}

func (h *uploadsHTTP) writeAssignFailure(w http.ResponseWriter, r *http.Request, results []bookheap.AssignResult) {
	detail := "The upload was stored but could not be queued for import."
	if len(results) > 0 && results[0].Error != nil {
		detail = *results[0].Error
	}
	WriteProblem(w, h.logger, http.StatusConflict, detail)
}

// decide resolves a paused upload by attaching it to an existing book,
// importing it as a new book or discarding it.
func (h *uploadsHTTP) decide(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	itemID, ok := h.catalog.pathID(w, r, "itemID")
	if !ok {
		return
	}
	var body struct {
		Action       string `json:"action"`
		AttachBookID *int64 `json:"attach_book_id"`
	}
	if !h.catalog.decodeJSON(w, r, &body) {
		return
	}
	switch body.Action {
	case "attach", "new", "discard":
	default:
		h.catalog.writeError(w, r, fmt.Errorf("%w: the upload decision is invalid", catalog.ErrInvalid))
		return
	}
	var attachBookID int64
	if body.AttachBookID != nil {
		attachBookID = *body.AttachBookID
	}
	item, job, err := h.bookheap.DecideItem(r.Context(), viewer, itemID, body.Action, attachBookID)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	if body.Action == "discard" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var jobID any
	if job != nil {
		jobID = job.ID
	}
	h.catalog.writeJSON(w, http.StatusAccepted, map[string]any{"item": item, "import_job_id": jobID})
}

// restore commits a discarded duplicate back into the catalog.
func (h *uploadsHTTP) restore(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	itemID, ok := h.catalog.pathID(w, r, "itemID")
	if !ok {
		return
	}
	bookID, bookFileID, err := h.bookheap.RestoreItem(r.Context(), viewer, itemID)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]int64{"book_id": bookID, "book_file_id": bookFileID})
}

func (h *uploadsHTTP) history(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	values, ok := h.catalog.query(w, r, "limit", "cursor", "q")
	if !ok {
		return
	}
	limit := 50
	if value := values.Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The page limit must be between 1 and 100.")
			return
		}
		limit = parsed
	}
	var cursor int64
	if value := values.Get("cursor"); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed < 1 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The upload cursor is invalid.")
			return
		}
		cursor = parsed
	}
	page, err := h.uploads.History(r.Context(), viewer, values.Get("q"), limit, cursor)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, page)
}

func (h *uploadsHTTP) getLimits(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	if !viewer.IsAdmin {
		h.catalog.writeError(w, r, catalog.ErrForbidden)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]uploads.Limits{"limits": h.uploads.GetLimits(r.Context())})
}

func (h *uploadsHTTP) updateLimits(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var limits uploads.Limits
	if !h.catalog.decodeJSON(w, r, &limits) {
		return
	}
	updated, err := h.uploads.UpdateLimits(r.Context(), viewer, limits)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]uploads.Limits{"limits": updated})
}

func (h *uploadsHTTP) listSubmissions(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	values, ok := h.catalog.query(w, r, "limit", "cursor", "q")
	if !ok {
		return
	}
	limit := 50
	if value := values.Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The page limit must be between 1 and 100.")
			return
		}
		limit = parsed
	}
	var cursor int64
	if value := values.Get("cursor"); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed < 1 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "The submission cursor is invalid.")
			return
		}
		cursor = parsed
	}
	items, next, err := h.bookheap.ListSubmissions(r.Context(), viewer, values.Get("q"), limit, cursor)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (h *uploadsHTTP) getSubmission(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	item, err := h.bookheap.GetSubmission(r.Context(), viewer, id)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]bookheap.Item{"submission": item})
}

func (h *uploadsHTTP) submissionFile(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	file, info, name, err := h.bookheap.SubmissionFile(r.Context(), viewer, id)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	defer file.Close()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", submissionContentType(name))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": filepath.Base(name)}))
	// The admin preview embeds this file in a same-origin iframe, so relax only
	// the global frame denial while keeping every other directive.
	w.Header().Set("Content-Security-Policy", filePreviewContentSecurityPolicy)
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// submissionContentType maps the ebook formats the preview uses to their
// canonical media types before falling back to the platform MIME table.
func submissionContentType(name string) string {
	extension := strings.ToLower(filepath.Ext(name))
	switch extension {
	case ".pdf":
		return "application/pdf"
	case ".epub":
		return "application/epub+zip"
	}
	contentType := mime.TypeByExtension(extension)
	if contentType == "" {
		return "application/octet-stream"
	}
	return contentType
}

func (h *uploadsHTTP) submissionCover(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	content, err := h.bookheap.SubmissionCover(r.Context(), viewer, id)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.catalog.serveContent(w, r, content, false)
}

func (h *uploadsHTTP) approve(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	results, err := h.bookheap.ApproveSubmission(r.Context(), viewer, id)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusAccepted, map[string]any{"results": results})
}

func (h *uploadsHTTP) approveBatch(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if !h.catalog.decodeJSON(w, r, &body) {
		return
	}
	results, err := h.bookheap.ApproveSubmissions(r.Context(), viewer, body.IDs)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusAccepted, map[string]any{"results": results})
}

func (h *uploadsHTTP) deleteSubmission(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.bookheap.DeleteSubmission(r.Context(), viewer, id); err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *uploadsHTTP) reject(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !h.catalog.decodeJSON(w, r, &body) {
		return
	}
	item, err := h.bookheap.GetSubmission(r.Context(), viewer, id)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	if err := h.bookheap.RejectSubmission(r.Context(), viewer, id, body.Reason); err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	if item.AddedBy != nil {
		if err := h.uploads.NotifySubmissionRejected(r.Context(), id, *item.AddedBy, item.Title, body.Reason); err != nil {
			h.logger.Error("notify rejected submission", "request_id", RequestID(r), "error", err)
		}
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
