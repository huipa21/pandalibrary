package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/maintenance"

	"github.com/go-chi/chi/v5"
)

const siteJSONLimit = 4097

type siteHTTP struct {
	mode   *maintenance.Mode
	logger *slog.Logger
}

// siteStatus is the public maintenance description the web client parses.
// Field names are part of that contract.
type siteStatus struct {
	Enabled           bool   `json:"enabled"`
	Reason            string `json:"reason,omitempty"`
	Since             string `json:"since,omitempty"`
	RestartsInSeconds *int   `json:"restarts_in_seconds,omitempty"`
	Message           string `json:"message,omitempty"`
}

// SiteMount registers the public site status and the administrator-only
// maintenance switch.
func SiteMount(mode *maintenance.Mode, authentication *auth.Service, logger *slog.Logger) Mount {
	h := &siteHTTP{mode: mode, logger: logger}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Get("/api/v1/site", h.status)
		router.Group(func(admin chi.Router) {
			admin.Use(SessionMiddleware(authentication, logger))
			admin.Use(RequireRole("admin", logger))
			admin.With(cookieProtection).Put("/api/v1/admin/site/maintenance", h.setMaintenance)
		})
	}
}

func (h *siteHTTP) respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		h.logger.Error("write site response", "error", err)
	}
}

// statusView maps the persisted state onto the public shape: an open site only
// reports enabled=false, and a restart countdown exists only while a restart is
// both scheduled and the site is closed.
func statusView(state maintenance.State) siteStatus {
	view := siteStatus{Enabled: state.Enabled}
	if !state.Enabled {
		return view
	}
	view.Reason = state.Reason
	if !state.Since.IsZero() {
		view.Since = state.Since.UTC().Format(time.RFC3339)
	}
	if !state.RestartsAt.IsZero() {
		seconds := int(math.Ceil(time.Until(state.RestartsAt).Seconds()))
		if seconds < 0 {
			seconds = 0
		}
		view.RestartsInSeconds = &seconds
	}
	view.Message = state.Message
	return view
}

// siteStatusView wraps the maintenance object so the client can grow the
// response without renaming fields.
type siteStatusView struct {
	Maintenance siteStatus `json:"maintenance"`
}

func (h *siteHTTP) status(w http.ResponseWriter, _ *http.Request) {
	h.respond(w, http.StatusOK, siteStatusView{Maintenance: statusView(h.mode.State())})
}

func (h *siteHTTP) setMaintenance(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, siteJSONLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || body.Enabled == nil {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Supply {\"enabled\":true|false}.")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Expected one JSON object.")
		return
	}
	var err error
	if *body.Enabled {
		err = h.mode.Enable(maintenance.ReasonManual)
	} else {
		// Disable also clears a scheduled restart, so it needs no CancelRestart.
		err = h.mode.Disable()
	}
	if err != nil {
		h.logger.Error("update maintenance mode", "request_id", RequestID(r), "error", err)
		WriteProblem(w, h.logger, http.StatusInternalServerError, "Could not update maintenance mode.")
		return
	}
	h.respond(w, http.StatusOK, siteStatusView{Maintenance: statusView(h.mode.State())})
}
