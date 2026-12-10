package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
)

type uploadLimitExceeded interface {
	UploadLimit() (scope, window string, limit, used, requested, retryAfter int64)
}

// writeUploadLimitProblem maps a refused upload to 429 with the window, limit,
// usage and retry hint the upload dialog shows.
func writeUploadLimitProblem(w http.ResponseWriter, logger *slog.Logger, err error) bool {
	var limit uploadLimitExceeded
	if !errors.As(err, &limit) {
		return false
	}
	scope, window, allowed, used, requested, retryAfter := limit.UploadLimit()
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.FormatInt(retryAfter, 10))
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteProblemWith(w, logger, http.StatusTooManyRequests, "", map[string]any{
		"code":        "upload_limit_exceeded",
		"scope":       scope,
		"window":      window,
		"limit":       allowed,
		"used":        used,
		"requested":   requested,
		"retry_after": retryAfter,
	})
	return true
}
