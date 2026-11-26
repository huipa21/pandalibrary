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
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats", handler.get)
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/history", handler.history)
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/books", handler.books)
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/reading", handler.reading)
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/reading/recent", handler.recent)
		router.With(SessionMiddleware(authentication, logger)).Get("/api/v1/stats/reading/recent/book", handler.recentBook)
	}
}

func (h *statsHTTP) reading(w http.ResponseWriter, r *http.Request) {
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
	result, err := h.service.Reading(r.Context(), stats.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin",
	}, year, values.Get("timezone"))
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("reading stats request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write reading stats response", "error", err)
	}
}

func (h *statsHTTP) recent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	days, daysErr := strconv.Atoi(values.Get("days"))
	if err != nil || len(values) != 2 || len(values["days"]) != 1 || len(values["timezone"]) != 1 ||
		values.Get("timezone") == "" || daysErr != nil || !jsonIntegerString(values.Get("days"), days) ||
		!validRecentDays(days) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Exactly one days (7, 30, or 90) and timezone parameter are required.")
		return
	}
	result, err := h.service.ReadingRecent(r.Context(), stats.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin",
	}, days, values.Get("timezone"))
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("recent reading stats request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write recent reading stats response", "error", err)
	}
}

func (h *statsHTTP) recentBook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	bookID, bookErr := strconv.ParseInt(values.Get("book_id"), 10, 64)
	days, daysErr := strconv.Atoi(values.Get("days"))
	if err != nil || len(values) != 3 || len(values["book_id"]) != 1 || len(values["days"]) != 1 ||
		len(values["timezone"]) != 1 || values.Get("timezone") == "" ||
		bookErr != nil || bookID < 1 || strconv.FormatInt(bookID, 10) != values.Get("book_id") ||
		daysErr != nil || !jsonIntegerString(values.Get("days"), days) || !validRecentDays(days) {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Exactly one book_id, days (7, 30, or 90), and timezone parameter are required.")
		return
	}
	result, err := h.service.ReadingRecentBook(r.Context(), stats.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin",
	}, bookID, days, values.Get("timezone"))
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("recent book stats request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write recent book stats response", "error", err)
	}
}

func validRecentDays(days int) bool {
	return days == 7 || days == 30 || days == 90
}

func jsonIntegerString(value string, parsed int) bool {
	return strconv.Itoa(parsed) == value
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
		UserID: user.ID, IsAdmin: user.Role == "admin",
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

func (h *statsHTTP) history(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	valid := err == nil && (len(values) == 3 || len(values) == 4)
	for key, entries := range values {
		if (key != "year" && key != "timezone" && key != "limit" && key != "cursor") ||
			len(entries) != 1 || entries[0] == "" {
			valid = false
		}
	}
	all := values.Get("year") == "all"
	year := 0
	var yearErr error
	if !all {
		year, yearErr = strconv.Atoi(values.Get("year"))
	}
	limit, limitErr := strconv.Atoi(values.Get("limit"))
	yearValid := all || (yearErr == nil && strconv.Itoa(year) == values.Get("year"))
	if !valid || !yearValid || limitErr != nil || values.Get("timezone") == "" ||
		strconv.Itoa(limit) != values.Get("limit") {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Exactly one year (YYYY or all), timezone, and limit, and at most one cursor are required.")
		return
	}
	viewer := stats.Viewer{UserID: user.ID, IsAdmin: user.Role == "admin"}
	var result stats.HistoryResponse
	if all {
		result, err = h.service.HistoryAll(r.Context(), viewer, values.Get("timezone"), limit, values.Get("cursor"))
	} else {
		result, err = h.service.History(r.Context(), viewer, year, values.Get("timezone"), limit, values.Get("cursor"))
	}
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("stats history request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write stats history response", "error", err)
	}
}

type statsHTTP struct {
	service *stats.Service
	logger  *slog.Logger
}

func (h *statsHTTP) get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := ViewerFromRequest(r)
	if !ok {
		WriteProblem(w, h.logger, http.StatusUnauthorized, "")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(values) != 3 {
		WriteProblem(w, h.logger, http.StatusBadRequest, "Exactly one from, to, and timezone parameter is required.")
		return
	}
	for _, key := range []string{"from", "to", "timezone"} {
		if len(values[key]) != 1 || values[key][0] == "" {
			WriteProblem(w, h.logger, http.StatusBadRequest, "Exactly one from, to, and timezone parameter is required.")
			return
		}
	}
	result, err := h.service.Get(r.Context(), stats.Viewer{
		UserID: user.ID, IsAdmin: user.Role == "admin",
	}, values.Get("from"), values.Get("to"), values.Get("timezone"))
	if err != nil {
		if errors.Is(err, stats.ErrInvalid) {
			WriteProblem(w, h.logger, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid stats request: "))
		} else {
			h.logger.Error("stats request failed", "request_id", RequestID(r), "error", err)
			WriteProblem(w, h.logger, http.StatusInternalServerError, "")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		h.logger.Error("write stats response", "error", err)
	}
}
