// Package api is fulfilment's staff-only REST API, used by the ops console.
package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/fulfilment/internal/store"
)

// HTTP serves the ops endpoints.
type HTTP struct {
	Store    *store.Store
	SpeedKmh float64
	OnPacked func()
	Log      *slog.Logger
}

// Routes registers the endpoints (all staff only).
func (h *HTTP) Routes(r chi.Router) {
	r.Route("/v1/ops", func(r chi.Router) {
		r.Use(httpx.RequireRole(httpx.RoleStaff))
		r.Get("/picks", h.picks)
		r.Get("/picks/{orderID}", h.pick)
		r.Post("/picks/{orderID}/start", h.start)
		r.Post("/picks/{orderID}/items/{productID}", h.mark)
		r.Post("/picks/{orderID}/complete", h.complete)
		r.Post("/picks/{orderID}/pack", h.pack)
		r.Get("/riders", h.riders)
		r.Get("/riders/check", h.checkRiders)
		r.Get("/deliveries", h.deliveries)
		r.Post("/deliveries/{orderID}/start", h.startDelivery)
		r.Post("/deliveries/{orderID}/deliver", h.deliver)
	})
}

func (h *HTTP) picks(w http.ResponseWriter, r *http.Request) {
	tasks, err := h.Store.ActiveTasks(r.Context(), r.URL.Query().Get("store_id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"picks": tasks})
}

func (h *HTTP) pick(w http.ResponseWriter, r *http.Request) {
	t, err := h.Store.Task(r.Context(), chi.URLParam(r, "orderID"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *HTTP) respondTask(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.pick(w, r)
}

func (h *HTTP) start(w http.ResponseWriter, r *http.Request) {
	h.respondTask(w, r, h.Store.StartPicking(r.Context(), chi.URLParam(r, "orderID")))
}

func (h *HTTP) mark(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PickedQty *int `json:"picked_qty"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if in.PickedQty == nil {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "picked_qty", Message: "required (0 means missing)"}))
		return
	}
	h.respondTask(w, r, h.Store.SetPicked(r.Context(), chi.URLParam(r, "orderID"), chi.URLParam(r, "productID"), *in.PickedQty))
}

func (h *HTTP) complete(w http.ResponseWriter, r *http.Request) {
	h.respondTask(w, r, h.Store.CompletePicking(r.Context(), chi.URLParam(r, "orderID")))
}

func (h *HTTP) pack(w http.ResponseWriter, r *http.Request) {
	err := h.Store.Pack(r.Context(), chi.URLParam(r, "orderID"))
	if err == nil && h.OnPacked != nil {
		h.OnPacked()
	}
	h.respondTask(w, r, err)
}

func (h *HTTP) riders(w http.ResponseWriter, r *http.Request) {
	riders, err := h.Store.Riders(r.Context(), r.URL.Query().Get("store_id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"riders": riders})
}

func (h *HTTP) checkRiders(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.CheckRiders(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": len(v) == 0, "violations": v})
}

func (h *HTTP) deliveries(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.Deliveries(r.Context(), r.URL.Query().Get("store_id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deliveries": list})
}

func (h *HTTP) startDelivery(w http.ResponseWriter, r *http.Request) {
	h.respondTask(w, r, h.Store.StartDelivery(r.Context(), chi.URLParam(r, "orderID"), h.SpeedKmh))
}

func (h *HTTP) deliver(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code          string `json:"code"`
		CashCollected bool   `json:"cash_collected"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	err := h.Store.DeliverWithCode(r.Context(), chi.URLParam(r, "orderID"), in.Code, in.CashCollected)
	if err == nil && h.OnPacked != nil {
		h.OnPacked() // a rider just became free
	}
	h.respondTask(w, r, err)
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		problem.Write(w, r, problem.New(http.StatusNotFound, "not found"))
	case errors.Is(err, domain.ErrWrongState):
		problem.Write(w, r, problem.New(http.StatusConflict, err.Error()).WithType("wrong-state"))
	case errors.Is(err, domain.ErrCollectCash):
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity, err.Error()).WithType("collect-cash"))
	case errors.Is(err, domain.ErrWrongCode):
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity, err.Error()).WithType("wrong-delivery-code"))
	case errors.Is(err, domain.ErrUnmarkedItems):
		problem.Write(w, r, problem.New(http.StatusConflict, err.Error()).WithType("unmarked-items"))
	case errors.Is(err, domain.ErrBadQty):
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "picked_qty", Message: err.Error()}))
	default:
		h.Log.ErrorContext(r.Context(), "request failed", slog.Any("error", err))
		problem.Write(w, r, problem.New(http.StatusInternalServerError, "unexpected error"))
	}
}
