// Package api serves the SSE streams and the dead-letter listing.
package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/hub"
	"github.com/itsnjstyle27/squirtle/services/notification/internal/store"
)

// HTTP serves the endpoints.
type HTTP struct {
	Store *store.Store
	Hub   *hub.Hub
	Log   *slog.Logger
}

// Routes registers the endpoints.
func (h *HTTP) Routes(r chi.Router) {
	r.With(httpx.RequireUser).Get("/v1/events/stream", h.customerStream)
	r.Route("/v1/ops", func(r chi.Router) {
		r.Use(httpx.RequireRole(httpx.RoleStaff))
		r.Get("/events/stream", h.staffStream)
		r.Get("/dlq", h.deadLetters)
	})
}

// customerStream sends one user's order updates. A reconnecting client sends
// Last-Event-ID and first receives what it missed.
func (h *HTTP) customerStream(w http.ResponseWriter, r *http.Request) {
	user := httpx.UserFrom(r.Context())
	sub := h.Hub.Customer(user.ID)
	defer h.Hub.Remove(sub)

	var replay []hub.Message
	if last, err := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64); err == nil && last > 0 {
		replay, err = h.Store.Since(r.Context(), user.ID, last, 200)
		if err != nil {
			h.Log.WarnContext(r.Context(), "replay failed", slog.Any("error", err))
		}
	}
	h.stream(w, r, sub, replay)
}

// staffStream sends every event for one store (or all stores).
func (h *HTTP) staffStream(w http.ResponseWriter, r *http.Request) {
	sub := h.Hub.Staff(r.URL.Query().Get("store_id"))
	defer h.Hub.Remove(sub)
	h.stream(w, r, sub, nil)
}

func (h *HTTP) stream(w http.ResponseWriter, r *http.Request, sub *hub.Subscriber, replay []hub.Message) {
	ctx, cancel := httpx.UntilShutdown(r.Context())
	defer cancel()
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // streams outlive any write timeout
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	// Tell the browser how long to wait before reconnecting.
	if _, err := fmt.Fprint(w, "retry: 2000\n\n"); err != nil {
		return
	}
	for _, m := range replay {
		if writeEvent(w, m) != nil {
			return
		}
	}
	if rc.Flush() != nil {
		return
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-sub.C:
			if writeEvent(w, m) != nil {
				return
			}
		case <-heartbeat.C:
			// A comment line keeps proxies from closing an idle connection.
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
	}
}

func writeEvent(w http.ResponseWriter, m hub.Message) error {
	if m.ID > 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", m.ID); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", m.Type, m.Data)
	return err
}

func (h *HTTP) deadLetters(w http.ResponseWriter, r *http.Request) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 || limit > 500 {
		limit = 100
	}
	list, total, err := h.Store.DeadLetters(r.Context(), limit)
	if err != nil {
		h.Log.ErrorContext(r.Context(), "dlq listing failed", slog.Any("error", err))
		problem.Write(w, r, problem.New(http.StatusInternalServerError, "unexpected error"))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"dead_letters": list, "total": total})
}
