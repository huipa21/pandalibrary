package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
)

type quotaExceeded interface {
	QuotaExceeded() (resource string, limit, used, requested int64)
}

// writeQuotaProblem maps a private-shelf quota failure to RFC 9457 and reports
// whether it handled err. Books exceed 409; files and bytes exceed 413.
func writeQuotaProblem(w http.ResponseWriter, logger *slog.Logger, err error) bool {
	var exceeded quotaExceeded
	if !errors.As(err, &exceeded) {
		return false
	}
	resource, limit, used, requested := exceeded.QuotaExceeded()
	status := http.StatusRequestEntityTooLarge
	if resource == "books" {
		status = http.StatusConflict
	}
	WriteProblemWith(w, logger, status, "", map[string]any{
		"code":      "quota_exceeded",
		"resource":  resource,
		"limit":     limit,
		"used":      used,
		"requested": requested,
	})
	return true
}
