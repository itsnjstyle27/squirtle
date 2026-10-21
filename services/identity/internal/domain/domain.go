// Package domain holds identity's business rules: OTP login, users and
// addresses. It knows nothing about HTTP, gRPC or SQL.
package domain

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"
)

// Errors the API layer maps to HTTP/gRPC statuses.
var (
	ErrNotFound        = errors.New("not found")
	ErrInvalidCode     = errors.New("invalid or expired code")
	ErrTooManyAttempts = errors.New("too many attempts; request a new code")
	ErrCooldown        = errors.New("a code was sent recently; wait before requesting another")
)

// ValidationError describes one bad input field.
type ValidationError struct{ Field, Message string }

func (e ValidationError) Error() string { return e.Field + ": " + e.Message }

// User is an account.
type User struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// Address is a saved delivery location.
type Address struct {
	ID        string    `json:"id"`
	UserID    string    `json:"-"`
	Label     string    `json:"label"`
	Line      string    `json:"line"`
	Lat       float64   `json:"lat"`
	Lng       float64   `json:"lng"`
	CreatedAt time.Time `json:"created_at"`
}

// Challenge is a pending OTP.
type Challenge struct {
	Email     string
	CodeHash  string
	ExpiresAt time.Time
	Attempts  int
	CreatedAt time.Time
}

// Repo is the persistence port implemented by internal/store.
type Repo interface {
	GetChallenge(ctx context.Context, email string) (Challenge, error)
	PutChallenge(ctx context.Context, c Challenge) error
	IncrementAttempts(ctx context.Context, email string) error
	DeleteChallenge(ctx context.Context, email string) error
	UpsertUser(ctx context.Context, id, email string) (User, error)
	GetUser(ctx context.Context, id string) (User, error)
	UpdateName(ctx context.Context, id, name string) (User, error)
	ListAddresses(ctx context.Context, userID string) ([]Address, error)
	CreateAddress(ctx context.Context, a Address) (Address, error)
	DeleteAddress(ctx context.Context, userID, id string) error
	GetAddress(ctx context.Context, userID, id string) (Address, error)
}

// OTP policy.
const (
	OTPLength      = 6
	OTPTTL         = 5 * time.Minute
	OTPMaxAttempts = 5
	OTPCooldown    = 20 * time.Second
)

// Service implements the use cases.
type Service struct {
	Repo  Repo
	Now   func() time.Time
	NewID func() string
}

// NormalizeEmail lower-cases and validates an email address.
func NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email[strings.LastIndex(email, "@"):], ".") {
		return "", ValidationError{"email", "must be a valid email address"}
	}
	return email, nil
}

func hashCode(email, code string) string {
	sum := sha256.Sum256([]byte(email + ":" + code))
	return hex.EncodeToString(sum[:])
}

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// RequestOTP creates a fresh code for email and returns it so the caller can
// deliver it. In this project delivery is mocked: dev mode shows it in the UI.
func (s *Service) RequestOTP(ctx context.Context, rawEmail string) (code string, err error) {
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return "", err
	}
	now := s.Now()
	if c, err := s.Repo.GetChallenge(ctx, email); err == nil && now.Sub(c.CreatedAt) < OTPCooldown {
		return "", ErrCooldown
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return "", err
	}
	code, err = newCode()
	if err != nil {
		return "", err
	}
	err = s.Repo.PutChallenge(ctx, Challenge{
		Email: email, CodeHash: hashCode(email, code), ExpiresAt: now.Add(OTPTTL), CreatedAt: now,
	})
	return code, err
}

// VerifyOTP checks the code and returns the (possibly new) user.
func (s *Service) VerifyOTP(ctx context.Context, rawEmail, code string) (User, error) {
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return User{}, err
	}
	c, err := s.Repo.GetChallenge(ctx, email)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrInvalidCode
	}
	if err != nil {
		return User{}, err
	}
	if c.Attempts >= OTPMaxAttempts {
		return User{}, ErrTooManyAttempts
	}
	if s.Now().After(c.ExpiresAt) {
		return User{}, ErrInvalidCode
	}
	if subtle.ConstantTimeCompare([]byte(hashCode(email, strings.TrimSpace(code))), []byte(c.CodeHash)) != 1 {
		if err := s.Repo.IncrementAttempts(ctx, email); err != nil {
			return User{}, err
		}
		return User{}, ErrInvalidCode
	}
	if err := s.Repo.DeleteChallenge(ctx, email); err != nil {
		return User{}, err
	}
	return s.Repo.UpsertUser(ctx, s.NewID(), email)
}

// UpdateName changes the display name.
func (s *Service) UpdateName(ctx context.Context, userID, name string) (User, error) {
	name = strings.TrimSpace(name)
	if len(name) == 0 || len(name) > 80 {
		return User{}, ValidationError{"name", "must be 1-80 characters"}
	}
	return s.Repo.UpdateName(ctx, userID, name)
}

// AddAddress validates and stores an address.
func (s *Service) AddAddress(ctx context.Context, a Address) (Address, error) {
	a.Label = strings.TrimSpace(a.Label)
	a.Line = strings.TrimSpace(a.Line)
	switch {
	case a.Label == "" || len(a.Label) > 30:
		return Address{}, ValidationError{"label", "must be 1-30 characters"}
	case a.Line == "" || len(a.Line) > 200:
		return Address{}, ValidationError{"line", "must be 1-200 characters"}
	case a.Lat < -90 || a.Lat > 90 || a.Lng < -180 || a.Lng > 180 || (a.Lat == 0 && a.Lng == 0):
		return Address{}, ValidationError{"lat", "lat/lng must be a real location"}
	}
	a.ID = s.NewID()
	return s.Repo.CreateAddress(ctx, a)
}
