// Package api is the order service's REST API: placing, reading and
// cancelling orders, plus read-only views for the ops console.
package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	catalogv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/catalog/v1"
	identityv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/identity/v1"
	inventoryv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/inventory/v1"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/order/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/order/internal/saga"
	"github.com/itsnjstyle27/squirtle/services/order/internal/store"
)

// HTTP serves the REST API.
type HTTP struct {
	Store     *store.Store
	Saga      *saga.Saga
	Identity  identityv1.IdentityServiceClient
	Catalog   catalogv1.CatalogServiceClient
	Inventory inventoryv1.InventoryServiceClient
	Idem      idempotency.Store
	Breaker   func() string
	Log       *slog.Logger
}

// Routes registers the endpoints.
func (h *HTTP) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireUser)
		r.With(idempotency.Middleware(idempotency.Options{Store: h.Idem, Logger: h.Log})).Post("/v1/orders", h.create)
		r.Post("/v1/orders/quote", h.quote)
		r.Get("/v1/checkout/options", h.checkoutOptions)
		r.Get("/v1/orders", h.list)
		r.Get("/v1/orders/{id}", h.get)
		r.Post("/v1/orders/{id}/cancel", h.cancel)
		r.Post("/v1/orders/{id}/rating", h.rate)
		r.Post("/v1/orders/{id}/issues", h.reportIssue)
	})
	r.Route("/v1/ops", func(r chi.Router) {
		r.Use(httpx.RequireRole(httpx.RoleStaff))
		r.Get("/orders", h.opsList)
		r.Get("/orders/stats", h.opsStats)
		r.Get("/orders/{id}", h.opsGet)
		r.Get("/sagas", h.opsSagas)
	})
}

type lineInput struct {
	ProductID string `json:"product_id"`
	Qty       int    `json:"qty"`
}

type createRequest struct {
	StoreID       string      `json:"store_id"`
	AddressID     string      `json:"address_id"`
	Items         []lineInput `json:"items"`
	CouponCode    string      `json:"coupon_code"`
	TipPaise      int64       `json:"tip_paise"`
	PaymentMethod string      `json:"payment_method"` // "online" (default) or "cod"
	Instructions  []string    `json:"instructions"`
	DeliveryNote  string      `json:"delivery_note"`
}

type quoteRequest struct {
	Items      []lineInput `json:"items"`
	CouponCode string      `json:"coupon_code"`
	TipPaise   int64       `json:"tip_paise"`
}

// mergeLines validates the lines and merges duplicates, keeping the order in
// which products first appear.
func mergeLines(w http.ResponseWriter, r *http.Request, in []lineInput) ([]string, map[string]int, bool) {
	qty := map[string]int{}
	var ids []string
	for _, it := range in {
		if it.ProductID == "" || it.Qty <= 0 || it.Qty > domain.MaxQtyPerLine {
			problem.Write(w, r, problem.Validation(problem.FieldError{Field: "items", Message: "each item needs a product_id and a qty between 1 and 20"}))
			return nil, nil, false
		}
		if _, dup := qty[it.ProductID]; !dup {
			ids = append(ids, it.ProductID)
		}
		qty[it.ProductID] += it.Qty
	}
	if len(ids) == 0 || len(ids) > domain.MaxLines {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "items", Message: "an order needs 1-30 different products"}))
		return nil, nil, false
	}
	return ids, qty, true
}

// price looks the lines up in catalog (current prices, never the browser's)
// and enforces availability and each product's per-order limit.
func (h *HTTP) price(w http.ResponseWriter, r *http.Request, ids []string, qty map[string]int) ([]domain.Line, []domain.PricedLine, bool) {
	prods, err := h.Catalog.GetProducts(r.Context(), &catalogv1.GetProductsRequest{ProductIds: ids})
	if err != nil {
		h.upstream(w, r, "catalog", err)
		return nil, nil, false
	}
	byID := map[string]*catalogv1.Product{}
	for _, p := range prods.GetProducts() {
		byID[p.GetId()] = p
	}
	lines := make([]domain.Line, 0, len(ids))
	priced := make([]domain.PricedLine, 0, len(ids))
	for _, id := range ids {
		p := byID[id]
		if p == nil || !p.GetActive() {
			problem.Write(w, r, problem.New(http.StatusConflict, "a product in your cart is no longer available").
				WithType("product-unavailable").With("product_id", id))
			return nil, nil, false
		}
		if limit := int(p.GetMaxPerOrder()); limit > 0 && qty[id] > limit {
			problem.Write(w, r, problem.New(http.StatusConflict, fmt.Sprintf("you can order at most %d of %s", limit, p.GetName())).
				WithType("max-per-order").With("product_id", id).With("max_per_order", limit))
			return nil, nil, false
		}
		lines = append(lines, domain.Line{
			ProductID: id, Name: p.GetName(), Unit: p.GetUnit(), Emoji: p.GetEmoji(), UnitPricePaise: p.GetPricePaise(), Qty: qty[id],
		})
		priced = append(priced, domain.PricedLine{UnitPricePaise: p.GetPricePaise(), MRPPaise: p.GetMrpPaise(), Qty: qty[id]})
	}
	return lines, priced, true
}

// offer is a coupon as shown in the cart: can it be used now, and how much
// would it save on this cart?
type offer struct {
	domain.Coupon
	Applicable  bool   `json:"applicable"`
	Reason      string `json:"reason,omitempty"`
	SavingPaise int64  `json:"saving_paise"`
}

func offers(priced []domain.PricedLine, firstOrder bool, at time.Time) []offer {
	out := make([]offer, 0, len(domain.Coupons))
	for _, c := range domain.Coupons {
		b, err := domain.Quote(domain.QuoteInput{Lines: priced, CouponCode: c.Code, At: at, FirstOrder: firstOrder}, domain.DefaultFees)
		o := offer{Coupon: c, Applicable: err == nil, SavingPaise: b.CouponDiscountPaise}
		switch {
		case err != nil:
			o.Reason = couponReason(err)
		case b.CouponDiscountPaise == 0:
			// Valid but pointless, e.g. free delivery on an order that already ships free.
			o.Applicable, o.Reason = false, "this order already gets that benefit"
		}
		out = append(out, o)
	}
	return out
}

func couponReason(err error) string {
	return strings.TrimPrefix(err.Error(), domain.ErrCoupon.Error()+": ")
}

// quote prices a cart exactly as placing the order would, for the cart page.
func (h *HTTP) quote(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in quoteRequest
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	ids, qty, ok := mergeLines(w, r, in.Items)
	if !ok {
		return
	}
	_, priced, ok := h.price(w, r, ids, qty)
	if !ok {
		return
	}
	n, err := h.Store.CountLiveOrders(ctx, h.Store.DB, httpx.UserFrom(ctx).ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	now := time.Now()
	bill, err := domain.Quote(domain.QuoteInput{Lines: priced, CouponCode: in.CouponCode, TipPaise: in.TipPaise, At: now, FirstOrder: n == 0}, domain.DefaultFees)
	if errors.Is(err, domain.ErrTip) {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "tip_paise", Message: err.Error()}))
		return
	}
	out := map[string]any{"bill": bill, "offers": offers(priced, n == 0, now), "coupon_error": nil}
	if errors.Is(err, domain.ErrCoupon) {
		out["coupon_error"] = couponReason(err)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// checkoutOptions lists what the checkout page offers: tip buttons,
// delivery instructions, payment methods and the fee policy.
func (h *HTTP) checkoutOptions(w http.ResponseWriter, _ *http.Request) {
	type option struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	instr := make([]option, 0, len(domain.Instructions))
	for _, id := range []string{"no_bell", "no_call", "leave_at_door", "leave_with_guard", "pet_at_home"} {
		instr = append(instr, option{ID: id, Label: domain.Instructions[id]})
	}
	issues := make([]option, 0, len(domain.IssueKinds))
	for _, id := range []string{"missing", "damaged", "wrong_item", "expired"} {
		issues = append(issues, option{ID: id, Label: domain.IssueKinds[id]})
	}
	f := domain.DefaultFees
	w.Header().Set("Cache-Control", "private, max-age=300")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"tip_choices_paise": domain.TipChoices, "max_tip_paise": f.MaxTip,
		"instructions": instr, "issue_kinds": issues, "max_delivery_note": domain.MaxDeliveryNote,
		"payment_methods": []option{{ID: string(domain.PayOnline), Label: "Pay online (UPI, card, net banking)"}, {ID: string(domain.PayCOD), Label: "Cash on delivery"}},
		"fees": map[string]any{
			"free_delivery_above_paise": f.FreeDeliveryAbove, "delivery_fee_paise": f.DeliveryFee,
			"handling_fee_paise": f.HandlingFee, "small_cart_below_paise": f.SmallCartBelow, "small_cart_fee_paise": f.SmallCartFee,
			"late_night_fee_paise": f.LateNightFee, "late_night_from_hour": f.LateNightFrom, "late_night_to_hour": f.LateNightTo,
		},
	})
}

// create places an order. It makes three synchronous calls, because the
// customer is waiting and every answer is needed now: identity (whose
// address?), inventory (which store serves it?), catalog (current prices).
// The bill is recomputed here from catalog prices with the same Quote the
// cart page used. Stock is reserved asynchronously by the saga right after.
func (h *HTTP) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := httpx.UserFrom(ctx)
	var in createRequest
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if in.StoreID == "" || in.AddressID == "" {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "store_id,address_id", Message: "required"}))
		return
	}
	method := domain.PaymentMethod(in.PaymentMethod)
	if method == "" {
		method = domain.PayOnline
	}
	if !method.Valid() {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "payment_method", Message: `must be "online" or "cod"`}))
		return
	}
	instructions := []string{}
	for _, id := range in.Instructions {
		if _, ok := domain.Instructions[id]; !ok {
			problem.Write(w, r, problem.Validation(problem.FieldError{Field: "instructions", Message: "unknown instruction " + strconv.Quote(id)}))
			return
		}
		if !slices.Contains(instructions, id) {
			instructions = append(instructions, id)
		}
	}
	note := strings.TrimSpace(in.DeliveryNote)
	if utf8.RuneCountInString(note) > domain.MaxDeliveryNote {
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "delivery_note", Message: "must be at most 140 characters"}))
		return
	}
	ids, qty, ok := mergeLines(w, r, in.Items)
	if !ok {
		return
	}

	// An earlier try may have stored the order but lost its response. Look
	// before pricing: that order counts against first-order offers, and its
	// products may be gone by now.
	key := r.Header.Get(idempotency.Header)
	prev, err := h.Store.FindByIdempotencyKey(ctx, user.ID, key)
	if err == nil {
		httpx.WriteJSON(w, http.StatusOK, prev)
		return
	}
	if !errors.Is(err, store.ErrNotFound) {
		h.fail(w, r, err)
		return
	}

	addr, err := h.Identity.GetAddress(ctx, &identityv1.GetAddressRequest{UserId: user.ID, AddressId: in.AddressID})
	if status.Code(err) == codes.NotFound {
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity, "unknown delivery address").WithType("unknown-address"))
		return
	}
	if err != nil {
		h.upstream(w, r, "identity", err)
		return
	}
	a := addr.GetAddress()
	svc, err := h.Inventory.FindStore(ctx, &inventoryv1.FindStoreRequest{Lat: a.GetLat(), Lng: a.GetLng()})
	if err != nil {
		h.upstream(w, r, "inventory", err)
		return
	}
	if !svc.GetServiceable() {
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity, "we don't deliver to this address yet").WithType("not-serviceable"))
		return
	}
	if svc.GetStore().GetId() != in.StoreID {
		problem.Write(w, r, problem.New(http.StatusConflict, "this address is served by a different store; your cart is for another area").
			WithType("store-mismatch").With("store_id", svc.GetStore().GetId()))
		return
	}
	lines, priced, ok := h.price(w, r, ids, qty)
	if !ok {
		return
	}
	o := domain.Order{
		ID:           uuid.Must(uuid.NewV7()).String(),
		UserID:       user.ID,
		CustomerName: addr.GetUserName(),
		Store:        domain.StoreRef{ID: svc.GetStore().GetId(), Name: svc.GetStore().GetName(), Lat: svc.GetStore().GetLat(), Lng: svc.GetStore().GetLng()},
		Address: domain.Address{
			Label: a.GetLabel(), Line: a.GetLine(), Lat: a.GetLat(), Lng: a.GetLng(),
			House: a.GetHouse(), Floor: a.GetFloor(), Landmark: a.GetLandmark(), ReceiverName: a.GetReceiverName(), ReceiverPhone: a.GetReceiverPhone(),
		},
		Status:        domain.Created,
		ETAMinutes:    int(svc.GetEtaMinutes()),
		Items:         lines,
		PaymentMethod: method,
		Instructions:  instructions,
		DeliveryNote:  note,
	}
	if o.Address.ReceiverName != "" {
		o.CustomerName = o.Address.ReceiverName
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		id := sc.TraceID().String()
		o.TraceID = &id
	}

	var existing bool
	err = pgx.BeginFunc(ctx, h.Store.DB, func(tx pgx.Tx) error {
		if err := h.Store.LockUser(ctx, tx, user.ID); err != nil {
			return err
		}
		n, err := h.Store.CountLiveOrders(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		bill, err := domain.Quote(domain.QuoteInput{Lines: priced, CouponCode: in.CouponCode, TipPaise: in.TipPaise, At: time.Now(), FirstOrder: n == 0}, domain.DefaultFees)
		if err != nil {
			return err
		}
		o.ApplyBill(bill)
		existing, err = h.Store.Insert(ctx, tx, &o, key)
		if err != nil || existing {
			return err
		}
		_, err = h.Store.Enqueue(ctx, tx, o.ID, saga.TaskReserveStock, "", map[string]any{})
		return err
	})
	switch {
	case errors.Is(err, domain.ErrTip):
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "tip_paise", Message: err.Error()}))
		return
	case errors.Is(err, domain.ErrCoupon):
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity, couponReason(err)).WithType("coupon-invalid"))
		return
	case err != nil:
		h.fail(w, r, err)
		return
	}
	if existing {
		prev, err := h.Store.FindByIdempotencyKey(ctx, user.ID, key)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, prev)
		return
	}
	h.Saga.Notify()
	created, err := h.Store.Get(ctx, h.Store.DB, o.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/v1/orders/"+o.ID)
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *HTTP) rate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		Stars      int    `json:"stars"`
		RiderStars *int   `json:"rider_stars"`
		Comment    string `json:"comment"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	comment := strings.TrimSpace(in.Comment)
	switch {
	case in.Stars < 1 || in.Stars > 5:
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "stars", Message: "must be 1-5"}))
		return
	case in.RiderStars != nil && (*in.RiderStars < 1 || *in.RiderStars > 5):
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "rider_stars", Message: "must be 1-5"}))
		return
	case utf8.RuneCountInString(comment) > 280:
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "comment", Message: "must be at most 280 characters"}))
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.Store.Rate(ctx, id, httpx.UserFrom(ctx).ID, domain.Rating{Stars: in.Stars, RiderStars: in.RiderStars, Comment: comment}); err != nil {
		h.fail(w, r, err)
		return
	}
	h.respondOrder(w, r, id)
}

func (h *HTTP) reportIssue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		Kind  string           `json:"kind"`
		Note  string           `json:"note"`
		Items []saga.IssueItem `json:"items"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.Saga.ReportIssue(ctx, id, httpx.UserFrom(ctx).ID, in.Kind, strings.TrimSpace(in.Note), in.Items); err != nil {
		h.fail(w, r, err)
		return
	}
	h.respondOrder(w, r, id)
}

func (h *HTTP) respondOrder(w http.ResponseWriter, r *http.Request, id string) {
	o, err := h.Store.Get(r.Context(), h.Store.DB, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, o)
}

func (h *HTTP) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListForUser(r.Context(), httpx.UserFrom(r.Context()).ID, limit(r, 50))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": list})
}

func (h *HTTP) get(w http.ResponseWriter, r *http.Request) {
	o, err := h.Store.Get(r.Context(), h.Store.DB, chi.URLParam(r, "id"))
	if err == nil && o.UserID != httpx.UserFrom(r.Context()).ID {
		err = store.ErrNotFound // never reveal that someone else's order exists
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, o)
}

func (h *HTTP) cancel(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := h.Saga.Cancel(ctx, id, httpx.UserFrom(ctx).ID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.respondOrder(w, r, id)
}

func (h *HTTP) opsList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := h.Store.ListOps(r.Context(), strings.ToUpper(q.Get("status")), q.Get("store_id"), limit(r, 100))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": list})
}

func (h *HTTP) opsGet(w http.ResponseWriter, r *http.Request) {
	h.respondOrder(w, r, chi.URLParam(r, "id"))
}

func (h *HTTP) opsStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.Store.Stats(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	pending, err := h.Store.PendingTasks(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"by_status": stats, "pending_saga_tasks": pending, "payment_breaker": h.Breaker(),
	})
}

func (h *HTTP) opsSagas(w http.ResponseWriter, r *http.Request) {
	tasks, err := h.Store.StuckTasks(r.Context(), 3, time.Minute, limit(r, 100))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"stuck_tasks": tasks})
}

func limit(r *http.Request, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 || n > 500 {
		return def
	}
	return n
}

func (h *HTTP) upstream(w http.ResponseWriter, r *http.Request, svc string, err error) {
	h.Log.WarnContext(r.Context(), "dependency call failed", slog.String("dependency", svc), slog.Any("error", err))
	code := http.StatusServiceUnavailable
	if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
		code = http.StatusGatewayTimeout
	}
	w.Header().Set("Retry-After", "2")
	problem.Write(w, r, problem.New(code, svc+" is temporarily unavailable; please retry").WithType("dependency-unavailable"))
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		problem.Write(w, r, problem.New(http.StatusNotFound, "order not found"))
	case errors.Is(err, saga.ErrNotCancellable):
		problem.Write(w, r, problem.New(http.StatusConflict, "this order is already packed or finished and can't be cancelled").WithType("not-cancellable"))
	case errors.Is(err, store.ErrNotRatable):
		problem.Write(w, r, problem.New(http.StatusConflict, err.Error()).WithType("not-ratable"))
	case errors.Is(err, saga.ErrIssueInvalid), errors.Is(err, saga.ErrIssueNote):
		problem.Write(w, r, problem.New(http.StatusUnprocessableEntity, err.Error()).WithType("issue-invalid"))
	case errors.Is(err, saga.ErrIssueDuplicate):
		problem.Write(w, r, problem.New(http.StatusConflict, err.Error()).WithType("issue-duplicate"))
	case errors.Is(err, saga.ErrIssueNotDelivered), errors.Is(err, saga.ErrIssueWindow), errors.Is(err, saga.ErrIssueCOD):
		problem.Write(w, r, problem.New(http.StatusConflict, err.Error()).WithType("issue-not-allowed"))
	default:
		h.Log.ErrorContext(r.Context(), "request failed", slog.Any("error", err))
		problem.Write(w, r, problem.New(http.StatusInternalServerError, "unexpected error"))
	}
}
