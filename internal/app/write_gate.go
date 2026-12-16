package app

import (
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"pandalibrary/internal/httpapi"
)

const (
	backupPathPrefix = "/api/v1/admin/backups"
	sitePathPrefix   = "/api/v1/admin/site"
)

// writeGate turns a running full-data backup or an enabled site-wide
// maintenance window into a read-only site: reads pass, mutations fail fast
// with 503 instead of hanging on the snapshot gate, and background writers
// still serialize through the gate. Recovery endpoints stay reachable so an
// operator can restore, cancel, or toggle maintenance while it is active.
func writeGate(next http.Handler, gate *sync.RWMutex, creating func() bool, readOnly func() (bool, string), logger *slog.Logger) http.Handler {
	backupReadOnly := func(w http.ResponseWriter) {
		w.Header().Set("Retry-After", "3")
		httpapi.WriteProblemWith(w, logger, http.StatusServiceUnavailable,
			"The site is read-only while a backup is being created. Retry shortly.",
			map[string]any{"maintenance": true, "retry_after": 3})
	}
	maintenanceReadOnly := func(w http.ResponseWriter, reason string) {
		w.Header().Set("Retry-After", "3")
		extensions := map[string]any{"maintenance": true, "retry_after": 3}
		if reason != "" {
			extensions["reason"] = reason
		}
		httpapi.WriteProblemWith(w, logger, http.StatusServiceUnavailable,
			"The site is read-only while maintenance is in progress. Retry shortly.", extensions)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if underPathPrefix(path, backupPathPrefix) || underPathPrefix(path, sitePathPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if path == "/healthz" || path == "/api/v1/version" || strings.HasPrefix(path, "/api/v1/auth/") {
			next.ServeHTTP(w, r)
			return
		}
		if readOnly != nil {
			if active, reason := readOnly(); active {
				maintenanceReadOnly(w, reason)
				return
			}
		}
		if creating != nil && creating() {
			backupReadOnly(w)
			return
		}
		if gate != nil {
			// TryRLock instead of RLock: a create that grabbed the exclusive
			// lock between the check and here must answer 503, not hang.
			if !gate.TryRLock() {
				backupReadOnly(w)
				return
			}
			defer gate.RUnlock()
		}
		next.ServeHTTP(w, r)
	})
}

func underPathPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}
