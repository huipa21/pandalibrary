package app

import (
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"pandalibrary/internal/httpapi"
)

const backupPathPrefix = "/api/v1/admin/backups"

// writeGate turns a running full-data backup into a read-only maintenance
// window: reads pass, mutations fail fast with 503 instead of hanging on the
// snapshot gate, and background writers still serialize through the gate.
func writeGate(next http.Handler, gate *sync.RWMutex, creating func() bool, logger *slog.Logger) http.Handler {
	readOnly := func(w http.ResponseWriter) {
		w.Header().Set("Retry-After", "3")
		httpapi.WriteProblemWith(w, logger, http.StatusServiceUnavailable,
			"The site is read-only while a backup is being created. Retry shortly.",
			map[string]any{"maintenance": true, "retry_after": 3})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == backupPathPrefix || strings.HasPrefix(path, backupPathPrefix+"/") {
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
		if creating != nil && creating() {
			readOnly(w)
			return
		}
		if gate != nil {
			// TryRLock instead of RLock: a create that grabbed the exclusive
			// lock between the check and here must answer 503, not hang.
			if !gate.TryRLock() {
				readOnly(w)
				return
			}
			defer gate.RUnlock()
		}
		next.ServeHTTP(w, r)
	})
}
