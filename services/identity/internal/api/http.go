// Package api exposes identity over REST (public, via the gateway) and gRPC
// (internal).
package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/itsnjstyle27/squirtle/pkg/httpx"
	"github.com/itsnjstyle27/squirtle/pkg/idempotency"
	"github.com/itsnjstyle27/squirtle/pkg/problem"
	"github.com/itsnjstyle27/squirtle/services/identity/internal/domain"
)

// HTTP serves the REST API.
type HTTP struct {
	Svc       *domain.Service
	Keys      []domain.SigningKey // newest first
	TokenTTL  time.Duration
	ExposeOTP bool // dev only: return the OTP in the response instead of "sending" it
	Idem      idempotency.Store
	Log       *slog.Logger
}

// Routes registers every endpoint on r.
func (h *HTTP) Routes(r chi.Router) {
	r.Get("/.well-known/jwks.json", h.jwks)
	r.Post("/v1/auth/otp", h.requestOTP)
	r.Post("/v1/auth/verify", h.verify)
	r.Group(func(r chi.Router) {
		r.Use(httpx.RequireUser)
		r.Get("/v1/me", h.me)
		r.Patch("/v1/me", h.updateMe)
		r.Get("/v1/me/addresses", h.listAddresses)
		r.With(idempotency.Middleware(idempotency.Options{Store: h.Idem, Logger: h.Log})).
			Post("/v1/me/addresses", h.createAddress)
		r.Put("/v1/me/addresses/{id}", h.updateAddress)
		r.Delete("/v1/me/addresses/{id}", h.deleteAddress)
	})
}

func (h *HTTP) jwks(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.WriteJSON(w, http.StatusOK, domain.JWKS(h.Keys))
}

func (h *HTTP) requestOTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	code, err := h.Svc.RequestOTP(r.Context(), in.Email)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := map[string]any{"sent": true, "expires_in": int(domain.OTPTTL.Seconds())}
	if h.ExposeOTP {
		out["dev_code"] = code
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *HTTP) verify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	u, err := h.Svc.VerifyOTP(r.Context(), in.Email, in.Code)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	token, err := domain.IssueToken(h.Keys[0], u, time.Now(), h.TokenTTL)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int(h.TokenTTL.Seconds()),
		"user":         u,
	})
}

func (h *HTTP) me(w http.ResponseWriter, r *http.Request) {
	u, err := h.Svc.Repo.GetUser(r.Context(), httpx.UserFrom(r.Context()).ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}

func (h *HTTP) updateMe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	u, err := h.Svc.UpdateName(r.Context(), httpx.UserFrom(r.Context()).ID, in.Name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}

func (h *HTTP) listAddresses(w http.ResponseWriter, r *http.Request) {
	list, err := h.Svc.Repo.ListAddresses(r.Context(), httpx.UserFrom(r.Context()).ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"addresses": list})
}

func (h *HTTP) createAddress(w http.ResponseWriter, r *http.Request) {
	var in addressInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	a, err := h.Svc.AddAddress(r.Context(), in.toDomain(httpx.UserFrom(r.Context()).ID, ""))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/v1/me/addresses/"+a.ID)
	httpx.WriteJSON(w, http.StatusCreated, a)
}

// addressInput is the body of POST and PUT /v1/me/addresses.
type addressInput struct {
	Label         string  `json:"label"`
	Line          string  `json:"line"`
	Lat           float64 `json:"lat"`
	Lng           float64 `json:"lng"`
	House         string  `json:"house"`
	Floor         string  `json:"floor"`
	Landmark      string  `json:"landmark"`
	ReceiverName  string  `json:"receiver_name"`
	ReceiverPhone string  `json:"receiver_phone"`
}

func (in addressInput) toDomain(userID, id string) domain.Address {
	return domain.Address{
		ID: id, UserID: userID, Label: in.Label, Line: in.Line, Lat: in.Lat, Lng: in.Lng,
		House: in.House, Floor: in.Floor, Landmark: in.Landmark, ReceiverName: in.ReceiverName, ReceiverPhone: in.ReceiverPhone,
	}
}

func (h *HTTP) updateAddress(w http.ResponseWriter, r *http.Request) {
	var in addressInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	a, err := h.Svc.UpdateAddress(r.Context(), in.toDomain(httpx.UserFrom(r.Context()).ID, chi.URLParam(r, "id")))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (h *HTTP) deleteAddress(w http.ResponseWriter, r *http.Request) {
	if err := h.Svc.Repo.DeleteAddress(r.Context(), httpx.UserFrom(r.Context()).ID, chi.URLParam(r, "id")); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ve domain.ValidationError
	switch {
	case errors.As(err, &ve):
		problem.Write(w, r, problem.Validation(problem.FieldError{Field: ve.Field, Message: ve.Message}))
	case errors.Is(err, domain.ErrNotFound):
		problem.Write(w, r, problem.New(http.StatusNotFound, "not found"))
	case errors.Is(err, domain.ErrInvalidCode):
		problem.Write(w, r, problem.New(http.StatusUnauthorized, err.Error()).WithType("invalid-otp"))
	case errors.Is(err, domain.ErrTooManyAttempts):
		problem.Write(w, r, problem.New(http.StatusTooManyRequests, err.Error()).WithType("otp-attempts-exceeded"))
	case errors.Is(err, domain.ErrCooldown):
		w.Header().Set("Retry-After", strconv.Itoa(int(domain.OTPCooldown.Seconds())))
		problem.Write(w, r, problem.New(http.StatusTooManyRequests, err.Error()).WithType("otp-cooldown"))
	default:
		h.Log.ErrorContext(r.Context(), "request failed", slog.Any("error", err))
		problem.Write(w, r, problem.New(http.StatusInternalServerError, "unexpected error"))
	}
}
