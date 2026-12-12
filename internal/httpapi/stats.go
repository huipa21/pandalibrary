package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/stats"

	"github.com/go-chi/chi/v5"
)

// StatsMount registers authenticated, read-only statistics endpoints.
func StatsMount(service *stats.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &statsHTTP{service: service, logger: logger}
	return func(router chi.Router, _ Middleware) {
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/books", handler.books)
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/reading/heatmap", handler.heatmap)
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/reading/section", handler.section)
	}
}

func (h *statsHTTP) heatmap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	year, yearErr := strconv.Atoi(values.Get("year"))
	if err != nil || len(values) != 2 || len(values["year"]) != 1 || len(values["timezone"]) != 1 ||
		yearErr != nil || len(values.Get("year")) != 4 || values.Get("year") != fmt.Sprintf("%04d", year) ||
		values.Get("timezone") == "" {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Exactly one YYYY year and timezone are required.")
		return
	}
	result, err := h.service.ReadingHeatmap(r.Context(), stats.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin", PrivateShelfUnlocked: user.PrivateShelfUnlocked,
	}, year, values.Get("timezone"))
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("reading heatmap request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write reading heatmap response", "error", err)
	}
}

func (h *statsHTTP) section(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	year, month, timezone, valid := parseSectionQuery(values)
	if err != nil || !valid {
		WriteProblem(w, h.logger, http.StatusBadRequest,
			"Exactly one YYYY year, optional month (0..12), and timezone are required.")
		return
	}
	result, err := h.service.ReadingSection(r.Context(), stats.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin", PrivateShelfUnlocked: user.PrivateShelfUnlocked,
	}, year, month, timezone)
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("reading section request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write reading section response", "error", err)
	}
}

// parseSectionQuery accepts exactly one canonical year, an optional month
// (0..12, defaulting to 0), and exactly one timezone. Any other key or a
// repeated key is rejected.
func parseSectionQuery(values url.Values) (year int, month int, timezone string, ok bool) {
	for key, items := range values {
		if key != "year" && key != "month" && key != "timezone" {
			return 0, 0, "", false
		}
		if len(items) != 1 {
			return 0, 0, "", false
		}
	}
	rawYear := values.Get("year")
	timezone = values.Get("timezone")
	if len(rawYear) != 4 || timezone == "" {
		return 0, 0, "", false
	}
	year, err := strconv.Atoi(rawYear)
	if err != nil || year < 1 || year > 9998 || rawYear != fmt.Sprintf("%04d", year) {
		return 0, 0, "", false
	}
	if items, present := values["month"]; present {
		if !digitsOnly(items[0]) {
			return 0, 0, "", false
		}
		month, err = strconv.Atoi(items[0])
		if err != nil || month < 0 || month > 12 {
			return 0, 0, "", false
		}
	}
	return year, month, timezone, true
}

func digitsOnly(value string) bool {
	if value == "" || len(value) > 2 {
		return false
	}
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func (h *statsHTTP) books(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(values) != 1 || len(values["timezone"]) != 1 || values.Get("timezone") == "" {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Exactly one timezone parameter is required.")
		return
	}
	result, err := h.service.Books(r.Context(), stats.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin", PrivateShelfUnlocked: user.PrivateShelfUnlocked,
	}, values.Get("timezone"))
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("books stats request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write books stats response", "error", err)
	}
}

type statsHTTP struct {
	service *stats.Service
	logger  *slog.Logger
}
