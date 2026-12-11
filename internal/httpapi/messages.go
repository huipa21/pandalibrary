package httpapi

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/messages"
)

type messagesHTTP struct {
	service *messages.Service
	catalog *catalogHTTP
}

// MessagesMount registers the persistent notification center.
func MessagesMount(service *messages.Service, catalogService *catalog.Service, authentication *auth.Service, logger *slog.Logger) Mount {
	handler := &messagesHTTP{service: service, catalog: &catalogHTTP{service: catalogService, logger: logger}}
	return func(router chi.Router, cookieProtection Middleware) {
		router.Group(func(secured chi.Router) {
			secured.Use(SessionMiddleware(authentication, logger))
			secured.Get("/api/v1/messages", handler.catalog.withViewer(handler.list))
			secured.Get("/api/v1/messages/unread-count", handler.catalog.withViewer(handler.unread))
			secured.With(cookieProtection).Delete("/api/v1/messages", handler.catalog.withViewer(handler.deleteMany))
			secured.With(cookieProtection).Post("/api/v1/messages/{id}/read", handler.catalog.withViewer(handler.markRead))
		})
	}
}

func (h *messagesHTTP) list(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	values, ok := h.catalog.query(w, r, "cursor", "limit")
	if !ok {
		return
	}
	limit := 30
	if value := values.Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			WriteProblem(w, h.catalog.logger, http.StatusBadRequest, "The page limit must be between 1 and 100.")
			return
		}
		limit = parsed
	}
	page, err := h.service.List(r.Context(), viewer, limit, values.Get("cursor"))
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, page)
}

func (h *messagesHTTP) unread(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	count, err := h.service.UnreadCount(r.Context(), viewer)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]int64{"unread": count})
}

func (h *messagesHTTP) markRead(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	id, ok := h.catalog.pathID(w, r, "id")
	if !ok {
		return
	}
	message, err := h.service.MarkRead(r.Context(), viewer, id)
	if err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	h.catalog.writeJSON(w, http.StatusOK, map[string]messages.Message{"message": message})
}

func (h *messagesHTTP) deleteMany(w http.ResponseWriter, r *http.Request, viewer catalog.Viewer) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if !h.catalog.decodeJSON(w, r, &body) {
		return
	}
	if _, err := h.service.DeleteMany(r.Context(), viewer, body.IDs); err != nil {
		h.catalog.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
