// Package api exposes payment over gRPC (the order saga), REST (the mock
// payment page) and an internal webhook endpoint (the mock provider).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	paymentv1 "github.com/itsnjstyle27/squirtle/contracts/gen/go/squirtle/payment/v1"
	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/domain"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/psp"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/store"
)

// HTTP serves REST and the webhook endpoint.
type HTTP struct {
	Store    *store.Store
	PSP      *psp.Provider
	Secret   []byte
	Idem     idempotency.Store
	Log      *slog.Logger
	Webhooks metric.Int64Counter
}

// Routes registers the endpoints. /internal/* is not in the gateway's route
// table, so only the provider (on the internal network) can reach it.
func (h *HTTP) Routes(r chi.Router) {
	r.Post("/internal/psp/webhook", h.webhook)
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireUser)
		r.Get("/v1/payments/{id}", h.get)
		r.With(idempotency.Middleware(idempotency.Options{Store: h.Idem, Logger: h.Log})).
			Post("/v1/payments/{id}/simulate", h.simulate)
	})
	r.With(httpx.RequireRole(httpx.RoleStaff)).Get("/v1/ops/payments/totals", h.totals)
}

func (h *HTTP) owned(w http.ResponseWriter, r *http.Request) (domain.Intent, bool) {
	in, err := h.Store.Get(r.Context(), chi.URLParam(r, "id"))
	if err == nil && in.UserID != httpx.UserFrom(r.Context()).ID {
		err = domain.ErrNotFound
	}
	if err != nil {
		h.fail(w, r, err)
		return in, false
	}
	return in, true
}

func (h *HTTP) get(w http.ResponseWriter, r *http.Request) {
	if in, ok := h.owned(w, r); ok {
		httpx.WriteJSON(w, http.StatusOK, in)
	}
}

// simulate is the mock checkout page's "pay" button. The provider answers
// asynchronously by webhook, as real ones do.
func (h *HTTP) simulate(w http.ResponseWriter, r *http.Request) {
	in, ok := h.owned(w, r)
	if !ok {
		return
	}
	var body struct {
		Outcome string `json:"outcome"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	switch body.Outcome {
	case domain.OutcomeSuccess, domain.OutcomeFail, domain.OutcomeTimeout:
	default:
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: "outcome", Message: "must be success, fail or timeout"}))
		return
	}
	in, err := h.Store.RecordSimulation(r.Context(), in.ID, body.Outcome)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.PSP.Charge(in.ID, body.Outcome)
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"intent": in, "outcome": body.Outcome})
}

func (h *HTTP) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil || !psp.Verify(h.Secret, body, r.Header.Get(psp.SignatureHeader)) {
		problem.Write(w, r, problem.New(http.StatusUnauthorized, domain.ErrBadSignature.Error()))
		return
	}
	var wh domain.Webhook
	if err := json.Unmarshal(body, &wh); err != nil || wh.EventID == "" || wh.IntentID == "" ||
		(wh.Type != domain.WebhookSucceeded && wh.Type != domain.WebhookFailed) {
		problem.Write(w, r, problem.New(http.StatusBadRequest, "malformed webhook"))
		return
	}
	dup, err := h.Store.ApplyWebhook(r.Context(), wh)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	result := "applied"
	if dup {
		result = "duplicate"
		h.Log.InfoContext(r.Context(), "duplicate webhook ignored", slog.String("event_id", wh.EventID))
	}
	h.Webhooks.Add(r.Context(), 1, metric.WithAttributes(attribute.String("result", result), attribute.String("type", wh.Type)))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"received": true, "duplicate": dup})
}

func (h *HTTP) totals(w http.ResponseWriter, r *http.Request) {
	t, err := h.Store.Totals(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		problem.Write(w, r, problem.New(http.StatusNotFound, "payment not found"))
	case errors.Is(err, domain.ErrNotPayable):
		problem.Write(w, r, problem.New(http.StatusConflict, err.Error()).WithType("not-payable"))
	default:
		h.Log.ErrorContext(r.Context(), "request failed", slog.Any("error", err))
		problem.Write(w, r, problem.New(http.StatusInternalServerError, "unexpected error"))
	}
}

// GRPC implements paymentv1.PaymentServiceServer for the order saga.
type GRPC struct {
	paymentv1.UnimplementedPaymentServiceServer
	Store *store.Store
	Log   *slog.Logger
}

// CreateIntent opens (or returns) the intent for an order.
func (g *GRPC) CreateIntent(ctx context.Context, req *paymentv1.CreateIntentRequest) (*paymentv1.CreateIntentResponse, error) {
	if req.GetOrderId() == "" || req.GetUserId() == "" || req.GetAmountPaise() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "order_id, user_id and a positive amount are required")
	}
	in, err := g.Store.CreateIntent(ctx, req.GetOrderId(), req.GetUserId(), req.GetAmountPaise())
	if errors.Is(err, domain.ErrAmountMismatch) {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	if err != nil {
		return nil, g.internal(ctx, err)
	}
	return &paymentv1.CreateIntentResponse{IntentId: in.ID, Status: in.Status}, nil
}

// CancelIntent cancels an unpaid intent and reports the outcome.
func (g *GRPC) CancelIntent(ctx context.Context, req *paymentv1.CancelIntentRequest) (*paymentv1.CancelIntentResponse, error) {
	st, err := g.Store.CancelIntent(ctx, req.GetOrderId(), req.GetReason())
	if errors.Is(err, domain.ErrNotFound) {
		return &paymentv1.CancelIntentResponse{Outcome: paymentv1.CancelOutcome_CANCEL_OUTCOME_NOT_FOUND}, nil
	}
	if err != nil {
		return nil, g.internal(ctx, err)
	}
	out := paymentv1.CancelOutcome_CANCEL_OUTCOME_CANCELLED
	switch st {
	case domain.Succeeded:
		out = paymentv1.CancelOutcome_CANCEL_OUTCOME_ALREADY_SUCCEEDED
	case domain.Failed:
		out = paymentv1.CancelOutcome_CANCEL_OUTCOME_ALREADY_FAILED
	}
	return &paymentv1.CancelIntentResponse{Outcome: out}, nil
}

// Refund returns money for a succeeded intent (idempotent by refund_id).
func (g *GRPC) Refund(ctx context.Context, req *paymentv1.RefundRequest) (*paymentv1.RefundResponse, error) {
	if req.GetRefundId() == "" || req.GetAmountPaise() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "refund_id and a positive amount are required")
	}
	total, err := g.Store.Refund(ctx, req.GetOrderId(), req.GetRefundId(), req.GetAmountPaise(), req.GetReason())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return nil, status.Error(codes.NotFound, err.Error())
	case errors.Is(err, domain.ErrNotRefundable):
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	case err != nil:
		return nil, g.internal(ctx, err)
	}
	return &paymentv1.RefundResponse{RefundId: req.GetRefundId(), TotalRefundedPaise: total}, nil
}

func (g *GRPC) internal(ctx context.Context, err error) error {
	g.Log.ErrorContext(ctx, "payment rpc failed", slog.Any("error", err))
	return status.Error(codes.Internal, "internal error")
}
