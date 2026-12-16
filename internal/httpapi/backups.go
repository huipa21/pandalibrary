package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/backup"
	"pandalibrary/internal/maintenance"

	"github.com/go-chi/chi/v5"
)

type backupHTTP struct {
	service *backup.Service
	mode    *maintenance.Mode
	logger  *slog.Logger
}

// BackupMount registers the full-data archive API (separate from DB maintenance).
func BackupMount(service *backup.Service, mode *maintenance.Mode, authentication *auth.Service, logger *slog.Logger) Mount {
	h := &backupHTTP{service: service, mode: mode, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(admin chi.Router) {
			admin.Use(SessionMiddleware(authentication, logger))
			admin.Use(RequireRole("admin", logger))
			admin.Get("/api/v1/admin/backups", h.list)
			admin.Get("/api/v1/admin/backups/media/{set}", h.media)
			admin.Get("/api/v1/admin/backups/{name}", h.download)
			admin.With(cookieProtection).Delete("/api/v1/admin/backups/{name}", h.remove)
			admin.With(cookieProtection).Delete("/api/v1/admin/backups/restore", h.discard)
			admin.With(cookieProtection).Post("/api/v1/admin/backups", h.create)
			admin.With(cookieProtection).Post("/api/v1/admin/backups/apply", h.apply)
			admin.With(cookieProtection).Post("/api/v1/admin/backups/restore", h.restore)
		})
	}
}

func (h *backupHTTP) respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write backup response", "error", err)
	}
}

func (h *backupHTTP) failure(w http.ResponseWriter, r *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		WriteProblem(w, h.logger, http.StatusRequestEntityTooLarge, "The backup exceeds the request size limit.")
	case errors.Is(err, backup.ErrPending):
		WriteProblem(w, h.logger, http.StatusConflict, "A restore is already staged. Restart the server to apply it.")
	case errors.Is(err, backup.ErrBusy):
		WriteProblem(w, h.logger, http.StatusConflict, "Another backup or restore operation is already running.")
	case errors.Is(err, backup.ErrPassphrase):
		WriteProblem(w, h.logger, http.StatusBadRequest, "Backup passphrase is missing, too short, or incorrect.")
	case errors.Is(err, backup.ErrInvalid):
		h.logger.Warn("backup validation failed", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusBadRequest, "Invalid, damaged, oversized, or incompatible backup archive.")
	case errors.Is(err, backup.ErrNotFound):
		WriteProblem(w, h.logger, http.StatusNotFound, "Backup not found.")
	default:
		h.logger.Error("backup operation failed", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "Backup operation failed; check server logs.")
	}
}

func (h *backupHTTP) list(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.List()
	if err != nil {
		h.failure(w, r, err)
		return
	}
	pending, err := h.service.PendingStatus()
	if err != nil {
		h.failure(w, r, err)
		return
	}
	meta, staged, err := h.service.PendingMeta()
	if err != nil {
		h.failure(w, r, err)
		return
	}
	payload := map[string]any{
		"backups": items, "restore_pending": pending,
		"restart_required":  pending,
		"max_archive_bytes": backup.MaxArchiveBytes,
		"progress":          h.service.Progress(),
	}
	if staged {
		payload["restore_kind"] = meta.Kind()
		payload["restore_error"] = meta.Error
	}
	// A recorded rejection is the outcome of the last startup and therefore
	// overrides a staged archive's error, which only exists while it is queued.
	failure, failed, err := h.service.Failure()
	if err != nil {
		h.failure(w, r, err)
		return
	}
	if failed {
		payload["restore_error"] = failure.Error
		payload["restore_failed_at"] = failure.At
	}
	h.respond(w, http.StatusOK, payload)
}

func (h *backupHTTP) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Passphrase string `json:"passphrase"`
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4097))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Supply a backup passphrase.")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected one JSON object.")
		return
	}
	if err := h.service.CreateAsync(r.Context(), body.Passphrase); err != nil {
		h.failure(w, r, err)
		return
	}
	h.respond(w, http.StatusAccepted, map[string]any{"status": "accepted"})
}

func (h *backupHTTP) download(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	file, err := h.service.Open(name)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	defer func() {
		if err := file.Close(); err != nil {
			h.logger.Error("close backup download", "error", err)
		}
	}()
	stat, err := file.Stat()
	if err != nil {
		h.failure(w, r, err)
		return
	}
	contentType := "application/gzip"
	if strings.HasSuffix(name, ".age") {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, name, stat.ModTime(), file)
}

// media serves the snapshot tar, optionally one volume. ServeContent turns the
// deterministic layout into byte ranges, so downloads can be resumed.
func (h *backupHTTP) media(w http.ResponseWriter, r *http.Request) {
	set := chi.URLParam(r, "set")
	part := 0
	if raw := r.URL.Query().Get("part"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Part must be a positive whole number.")
			return
		}
		part = value
	}
	download, err := h.service.OpenMedia(set, part)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	defer func() {
		if err := download.Close(); err != nil {
			h.logger.Error("close media download", "error", err)
		}
	}()
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", download.ETag)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": download.Name}))
	http.ServeContent(w, r, download.Name, download.Created, download)
}

func (h *backupHTTP) remove(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Delete(chi.URLParam(r, "name")); err != nil {
		h.failure(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *backupHTTP) restore(w http.ResponseWriter, r *http.Request) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected application/json or multipart/form-data.")
		return
	}
	switch contentType {
	case "application/json":
		h.restoreSaved(w, r)
	case "multipart/form-data":
		h.restoreUpload(w, r)
	default:
		WriteProblem(w, h.logger, http.StatusUnsupportedMediaType, "Expected application/json or multipart/form-data.")
	}
}

func (h *backupHTTP) restoreSaved(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name       string `json:"name"`
		Confirm    bool   `json:"confirm"`
		Passphrase string `json:"passphrase"`
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4097))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || !body.Confirm || body.Name == "" {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Supply {\"name\":\"full-…tar.gz.age\",\"confirm\":true,\"passphrase\":\"…\"}.")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected one JSON object.")
		return
	}
	file, err := h.service.Open(body.Name)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	defer func() {
		if err := file.Close(); err != nil {
			h.logger.Error("close restore source", "error", err)
		}
	}()
	result, err := h.service.Stage(r.Context(), file, body.Passphrase)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	h.respond(w, http.StatusAccepted, map[string]any{
		"status": "staged", "restart_required": true, "restore_pending": true,
		"kind": result.Kind, "set": result.Set, "missing": result.Missing, "total": result.Total,
		"message":   "Archive validated and staged. Restart PandaLibrary to replace the database. Changes made before restart will be discarded.",
		"staged_at": time.Now().UTC(),
	})
}

func (h *backupHTTP) restoreUpload(w http.ResponseWriter, r *http.Request) {
	// Stream parts: ParseMultipartForm could spool private archives into the
	// host's temporary directory. Confirm, kind and passphrase precede the file.
	reader, err := r.MultipartReader()
	if err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Invalid multipart upload.")
		return
	}
	confirm, err := reader.NextPart()
	if err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Send confirm=true before file.")
		return
	}
	value, readErr := io.ReadAll(io.LimitReader(confirm, 6))
	if confirm.FormName() != "confirm" || readErr != nil || strings.TrimSpace(string(value)) != "true" {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Send confirm=true before file.")
		return
	}
	var passphrase string
	kind := "database"
	part, err := reader.NextPart()
	if err != nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected a kind, passphrase, or file part.")
		return
	}
	if part.FormName() == "kind" {
		raw, readErr := io.ReadAll(io.LimitReader(part, 32))
		if readErr != nil {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Invalid upload kind.")
			return
		}
		kind = strings.TrimSpace(string(raw))
		if kind != "database" && kind != "media" {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Upload kind must be database or media.")
			return
		}
		if part, err = reader.NextPart(); err != nil {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Expected a passphrase or file part.")
			return
		}
	}
	if part.FormName() == "passphrase" {
		raw, readErr := io.ReadAll(io.LimitReader(part, backup.MaxPassphraseBytes+1))
		if readErr != nil || len(raw) > backup.MaxPassphraseBytes {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Backup passphrase is too large.")
			return
		}
		passphrase = string(raw)
		if part, err = reader.NextPart(); err != nil {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Expected a file part.")
			return
		}
	}
	if part.FormName() != "file" || part.FileName() == "" {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected a file part.")
		return
	}
	defer func() {
		if err := part.Close(); err != nil {
			h.logger.Error("close restore upload", "error", err)
		}
	}()
	if kind == "media" {
		result, err := h.service.StageMedia(r.Context(), part)
		if err != nil {
			h.failure(w, r, err)
			return
		}
		pending, err := h.service.PendingStatus()
		if err != nil {
			h.failure(w, r, err)
			return
		}
		h.respond(w, http.StatusAccepted, map[string]any{
			"status": "media_staged", "added": result.Added, "skipped": result.Skipped,
			"restore_pending": pending,
		})
		return
	}
	result, err := h.service.Stage(r.Context(), part, passphrase)
	if err != nil {
		h.failure(w, r, err)
		return
	}
	h.respond(w, http.StatusAccepted, map[string]any{
		"status": "staged", "restart_required": true, "restore_pending": true,
		"kind": result.Kind, "set": result.Set, "missing": result.Missing, "total": result.Total,
		"message":   "Archive validated and staged. Restart PandaLibrary to replace the database. Changes made before restart will be discarded.",
		"staged_at": time.Now().UTC(),
	})
}

const (
	defaultRestartSeconds = 30
	maxRestartSeconds     = 300
)

// apply closes the site for the staged restore and schedules the restart. The
// process itself is restarted by the application's restart watcher; this
// handler never waits for or triggers it.
func (h *backupHTTP) apply(w http.ResponseWriter, r *http.Request) {
	restartIn := defaultRestartSeconds
	var body struct {
		RestartInSeconds *int `json:"restart_in_seconds"`
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4097))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Supply {\"restart_in_seconds\":0-300} or an empty body.")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected one JSON object.")
		return
	}
	if body.RestartInSeconds != nil {
		if *body.RestartInSeconds < 0 || *body.RestartInSeconds > maxRestartSeconds {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Restart delay must be between 0 and 300 seconds.")
			return
		}
		restartIn = *body.RestartInSeconds
	}
	pending, err := h.service.PendingStatus()
	if err != nil {
		h.failure(w, r, err)
		return
	}
	if !pending {
		WriteProblem(w, h.logger, http.StatusConflict, "No restore is staged.")
		return
	}
	if err := h.mode.Enable(maintenance.ReasonRestore); err != nil {
		h.logger.Error("close site for staged restore", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "Could not schedule the restart.")
		return
	}
	restartAt := time.Now().UTC().Add(time.Duration(restartIn) * time.Second)
	if err := h.mode.ScheduleRestart(restartAt); err != nil {
		h.logger.Error("schedule restore restart", "request_id", RequestID(r), "error", err)
		// The maintenance window was opened for a restart that never got
		// scheduled, so reopen the site instead of leaving it closed.
		if disableErr := h.mode.Disable(); disableErr != nil {
			h.logger.Error("reopen site after failed restart schedule", "request_id", RequestID(r), "error", disableErr)
		}
		WriteProblem(w, h.logger, http.StatusInternalServerError, "Could not schedule the restart.")
		return
	}
	// A concurrent discard may have removed the staged restore after the first
	// check; then the scheduled restart has nothing to apply.
	pending, err = h.service.PendingStatus()
	if err != nil {
		h.failure(w, r, err)
		return
	}
	if !pending {
		if err := h.mode.Disable(); err != nil {
			h.logger.Error("reopen site after discarded restore", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "Could not reopen the site.")
			return
		}
		WriteProblem(w, h.logger, http.StatusConflict, "No restore is staged.")
		return
	}
	h.respond(w, http.StatusAccepted, map[string]any{
		"status": "restarting", "restart_in_seconds": restartIn, "restart_at": restartAt.Format(time.RFC3339),
	})
}

// discard drops a staged restore. A restore-driven maintenance window is
// closed with it, while a window an operator opened by hand stays open. A
// restore window first cancels the ticker so the scheduled restart cannot fire
// while the staged files are being removed; a busy Discard then leaves the site
// closed without a pending restart, which an operator can reopen by hand.
func (h *backupHTTP) discard(w http.ResponseWriter, r *http.Request) {
	restoreWindow := h.mode.State().Reason == maintenance.ReasonRestore
	if restoreWindow {
		if err := h.mode.CancelRestart(); err != nil {
			h.logger.Error("cancel restore restart", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "Could not cancel the scheduled restart.")
			return
		}
	}
	if err := h.service.Discard(); err != nil {
		h.failure(w, r, err)
		return
	}
	if restoreWindow {
		if err := h.mode.Disable(); err != nil {
			h.logger.Error("reopen site after discarding restore", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "Could not reopen the site.")
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
