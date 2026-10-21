// Package api exposes inventory over gRPC (the order saga and cart) and a
// small REST API (serviceability and stock badges for the browser,
// adjustments and hold inspection for operators).
package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/inventory/internal/store"
)

// StuckGrace is how far past expiry an ACTIVE hold must be before the system
// view calls it stuck (the sweeper runs every few seconds).
const StuckGrace = 30 * time.Second

// HTTP serves the REST API.
type HTTP struct {
	Store *store.Store
	Log   *slog.Logger
}

// Routes registers the endpoints.
func (h *HTTP) Routes(r chi.Router) {
	r.Get("/v1/serviceability", h.serviceability)
	r.Get("/v1/stores", h.stores)
	r.Get("/v1/stores/{storeID}/stock", h.stock)

	r.Route("/v1/ops", func(r chi.Router) {
		r.Use(httpx.RequireRole(httpx.RoleStaff))
		r.Get("/stores/{storeID}/inventory", h.levels)
		r.Post("/stores/{storeID}/inventory/{productID}/adjust", h.adjust)
		r.Get("/holds", h.holds)
		r.Get("/holds/stats", h.holdStats)
		r.Get("/inventory/reconcile", h.reconcile)
	})
}

func (h *HTTP) serviceability(w http.ResponseWriter, r *http.Request) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lng, err2 := strconv.ParseFloat(r.URL.Query().Get("lng"), 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "lat,lng", Message: "must be valid coordinates"}))
		return
	}
	stores, err := h.Store.Stores(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, domain.Nearest(stores, lat, lng))
}

func (h *HTTP) stores(w http.ResponseWriter, r *http.Request) {
	stores, err := h.Store.Stores(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stores": stores})
}

type availability struct {
	ProductID string `json:"product_id"`
	Available int    `json:"available"`
}

func (h *HTTP) stock(w http.ResponseWriter, r *http.Request) {
	storeID := chi.URLParam(r, "storeID")
	var ids []string
	if raw := r.URL.Query().Get("product_ids"); raw != "" {
		ids = strings.Split(raw, ",")
	}
	if ok, err := h.Store.StoreExists(r.Context(), storeID); err != nil || !ok {
		if err != nil {
			h.fail(w, r, err)
			return
		}
		problem.Write(w, r, problem.New(http.StatusNotFound, "unknown store"))
		return
	}
	avail, err := h.Store.Availability(r.Context(), storeID, ids)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]availability, 0, len(avail))
	for id, n := range avail {
		items = append(items, availability{ProductID: id, Available: n})
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"store_id": storeID, "items": items})
}

func (h *HTTP) levels(w http.ResponseWriter, r *http.Request) {
	levels, err := h.Store.Levels(r.Context(), chi.URLParam(r, "storeID"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": levels})
}

func (h *HTTP) adjust(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Delta  int    `json:"delta"`
		Reason string `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Delta == 0 || in.Delta < -10_000 || in.Delta > 10_000 || in.Reason == "" {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "delta,reason", Message: "delta must be non-zero and a reason is required"}))
		return
	}
	lvl, err := h.Store.Adjust(r.Context(), chi.URLParam(r, "storeID"), chi.URLParam(r, "productID"),
		in.Delta, in.Reason, "user:"+httpx.UserFrom(r.Context()).ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, lvl)
}

func (h *HTTP) holds(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 || limit > 500 {
		limit = 100
	}
	list, err := h.Store.Holds(r.Context(), q.Get("store_id"), strings.ToUpper(q.Get("status")), q.Get("stuck") == "true", StuckGrace, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"holds": list})
}

func (h *HTTP) holdStats(w http.ResponseWriter, r *http.Request) {
	st, err := h.Store.HoldStats(r.Context(), StuckGrace)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stats": st, "balanced": st.Balanced()})
}

func (h *HTTP) reconcile(w http.ResponseWriter, r *http.Request) {
	st, err := h.Store.HoldStats(r.Context(), StuckGrace)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	mismatches, err := h.Store.Reconcile(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ok := st.Balanced() && st.Stuck == 0 && len(mismatches) == 0
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok": ok, "hold_stats": st, "holds_balanced": st.Balanced(), "stock_mismatches": mismatches,
	})
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		problem.Write(w, r, problem.New(http.StatusNotFound, "not found"))
	case errors.Is(err, domain.ErrBelowReserved):
		problem.Write(w, r, problem.New(http.StatusConflict, err.Error()).WithType("below-reserved"))
	default:
		h.Log.ErrorContext(r.Context(), "request failed", slog.Any("error", err))
		problem.Write(w, r, problem.New(http.StatusInternalServerError, "unexpected error"))
	}
}
