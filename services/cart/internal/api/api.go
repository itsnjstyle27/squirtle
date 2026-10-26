// Package api is the cart's REST API and its adapters to catalog and
// inventory over gRPC.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	catalogv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/catalog/v1"
	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/cart/internal/domain"
)

// HTTP serves the REST API.
type HTTP struct {
	Svc *domain.Service
	Log *slog.Logger
}

// Routes registers the endpoints.
func (h *HTTP) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireUser)
		r.Get("/v1/cart", h.get)
		r.Put("/v1/cart/items/{productID}", h.setQty)
		r.Delete("/v1/cart", h.clear)
	})
}

func storeID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.URL.Query().Get("store_id")
	if id == "" {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "store_id", Message: "required"}))
		return "", false
	}
	return id, true
}

func (h *HTTP) get(w http.ResponseWriter, r *http.Request) {
	sid, ok := storeID(w, r)
	if !ok {
		return
	}
	cart, err := h.Svc.Get(r.Context(), httpx.UserFrom(r.Context()).ID, sid)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, cart)
}

func (h *HTTP) setQty(w http.ResponseWriter, r *http.Request) {
	sid, ok := storeID(w, r)
	if !ok {
		return
	}
	var in struct {
		Qty int `json:"qty"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	cart, err := h.Svc.SetQty(r.Context(), httpx.UserFrom(r.Context()).ID, sid, chi.URLParam(r, "productID"), in.Qty)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, cart)
}

func (h *HTTP) clear(w http.ResponseWriter, r *http.Request) {
	sid, ok := storeID(w, r)
	if !ok {
		return
	}
	if err := h.Svc.Repo.Clear(r.Context(), httpx.UserFrom(r.Context()).ID, sid); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	var short domain.InsufficientStock
	var over domain.OverLimit
	switch {
	case errors.As(err, &over):
		problem.Write(w, r, problem.New(http.StatusConflict, over.Error()).
			WithType("max-per-order").With("max_per_order", over.Limit))
	case errors.As(err, &short):
		problem.Write(w, r, problem.New(http.StatusConflict, "not enough stock for that quantity").
			WithType("insufficient-stock").With("available", short.Available))
	case errors.Is(err, domain.ErrInvalidQty), errors.Is(err, domain.ErrTooManyLines):
		problem.Write(w, r, problem.New(http.StatusBadRequest, err.Error()).WithType("invalid-cart"))
	case errors.Is(err, domain.ErrUnknownProduct):
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity, err.Error()).WithType("unknown-product"))
	default:
		h.Log.ErrorContext(r.Context(), "cart request failed", slog.Any("error", err))
		w.Header().Set("Retry-After", "2")
		problem.Write(w, r, problem.New(http.StatusServiceUnavailable, "cart is temporarily unavailable").WithType("dependency-unavailable"))
	}
}

// CatalogAdapter implements domain.Catalog over gRPC.
type CatalogAdapter struct {
	Client catalogv1.CatalogServiceClient
}

// Products returns the requested products by id.
func (c CatalogAdapter) Products(ctx context.Context, ids []string) (map[string]domain.Product, error) {
	resp, err := c.Client.GetProducts(ctx, &catalogv1.GetProductsRequest{ProductIds: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[string]domain.Product, len(resp.GetProducts()))
	for _, p := range resp.GetProducts() {
		out[p.GetId()] = domain.Product{
			ID: p.GetId(), Name: p.GetName(), Unit: p.GetUnit(), Emoji: p.GetEmoji(),
			PricePaise: p.GetPricePaise(), MRPPaise: p.GetMrpPaise(), Active: p.GetActive(), MaxPerOrder: int(p.GetMaxPerOrder()),
		}
	}
	return out, nil
}

// InventoryAdapter implements domain.Inventory over gRPC.
type InventoryAdapter struct {
	Client inventoryv1.InventoryServiceClient
}

// Available returns available units per product.
func (i InventoryAdapter) Available(ctx context.Context, storeID string, ids []string) (map[string]int, error) {
	resp, err := i.Client.GetAvailability(ctx, &inventoryv1.GetAvailabilityRequest{StoreId: storeID, ProductIds: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(resp.GetItems()))
	for _, it := range resp.GetItems() {
		out[it.GetProductId()] = int(it.GetAvailable())
	}
	return out, nil
}
