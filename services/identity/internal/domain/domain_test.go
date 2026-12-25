package domain

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
)

// memRepo is an in-memory Repo for testing the OTP rules.
type memRepo struct {
	challenges map[string]Challenge
	users      map[string]User
}

func newMemRepo() *memRepo {
	return &memRepo{challenges: map[string]Challenge{}, users: map[string]User{}}
}

func (m *memRepo) GetChallenge(_ context.Context, email string) (Challenge, error) {
	c, ok := m.challenges[email]
	if !ok {
		return c, ErrNotFound
	}
	return c, nil
}

func (m *memRepo) PutChallenge(_ context.Context, c Challenge) error {
	m.challenges[c.Email] = c
	return nil
}

func (m *memRepo) CountAttempt(ctx context.Context, email string) (Challenge, error) {
	c, err := m.GetChallenge(ctx, email)
	if err != nil {
		return c, err
	}
	c.Attempts++
	m.challenges[email] = c
	return c, nil
}

func (m *memRepo) DeleteChallenge(_ context.Context, email string) error {
	delete(m.challenges, email)
	return nil
}

func (m *memRepo) UpsertUser(_ context.Context, id, email string) (User, error) {
	if u, ok := m.users[email]; ok {
		return u, nil
	}
	u := User{ID: id, Email: email, Role: "customer"}
	m.users[email] = u
	return u, nil
}

func (m *memRepo) GetUser(context.Context, string) (User, error) { return User{}, ErrNotFound }

func (m *memRepo) UpdateName(context.Context, string, string) (User, error)    { return User{}, nil }
func (m *memRepo) ListAddresses(context.Context, string) ([]Address, error)    { return nil, nil }
func (m *memRepo) CreateAddress(_ context.Context, a Address) (Address, error) { return a, nil }
func (m *memRepo) UpdateAddress(_ context.Context, a Address) (Address, error) { return a, nil }
func (m *memRepo) DeleteAddress(context.Context, string, string) error         { return nil }
func (m *memRepo) GetAddress(context.Context, string, string) (Address, error) {
	return Address{}, ErrNotFound
}

func newService() (*Service, *memRepo, *time.Time) {
	repo := newMemRepo()
	now := time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC)
	n := 0
	svc := &Service{Repo: repo, Now: func() time.Time { return now }, NewID: func() string {
		n++
		return "user-" + string(rune('0'+n))
	}}
	return svc, repo, &now
}

func TestOTPHappyPath(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	code, err := svc.RequestOTP(ctx, "  Asha@Example.com ")
	if err != nil || len(code) != OTPLength {
		t.Fatalf("code %q err %v", code, err)
	}
	u, err := svc.VerifyOTP(ctx, "asha@example.com", code)
	if err != nil || u.Email != "asha@example.com" {
		t.Fatalf("verify: %+v %v", u, err)
	}
	if _, err := svc.VerifyOTP(ctx, "asha@example.com", code); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("a code must work only once, got %v", err)
	}
}

func TestOTPRules(t *testing.T) {
	ctx := context.Background()

	t.Run("expired code", func(t *testing.T) {
		svc, _, now := newService()
		code, _ := svc.RequestOTP(ctx, "a@b.co")
		*now = now.Add(OTPTTL + time.Second)
		if _, err := svc.VerifyOTP(ctx, "a@b.co", code); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("attempts are capped", func(t *testing.T) {
		svc, _, _ := newService()
		code, _ := svc.RequestOTP(ctx, "a@b.co")
		for range OTPMaxAttempts {
			_, _ = svc.VerifyOTP(ctx, "a@b.co", "000000x")
		}
		if _, err := svc.VerifyOTP(ctx, "a@b.co", code); !errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("correct code after too many attempts must fail, got %v", err)
		}
	})

	t.Run("cooldown between requests", func(t *testing.T) {
		svc, _, now := newService()
		_, _ = svc.RequestOTP(ctx, "a@b.co")
		if _, err := svc.RequestOTP(ctx, "a@b.co"); !errors.Is(err, ErrCooldown) {
			t.Fatalf("got %v", err)
		}
		*now = now.Add(OTPCooldown)
		if _, err := svc.RequestOTP(ctx, "a@b.co"); err != nil {
			t.Fatalf("after cooldown: %v", err)
		}
	})

	t.Run("bad email", func(t *testing.T) {
		svc, _, _ := newService()
		for _, e := range []string{"", "nope", "a@b", "Name <a@b.co>"} {
			var ve ValidationError
			if _, err := svc.RequestOTP(ctx, e); !errors.As(err, &ve) {
				t.Errorf("%q: got %v", e, err)
			}
		}
	})
}

func TestIssueTokenVerifiesWithPublicKey(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	tok, err := IssueToken(SigningKey{KID: "k1", Private: priv}, User{ID: "u1", Email: "a@b.co", Role: "staff"}, time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var claims Claims
	parsed, err := jwt.ParseWithClaims(tok, &claims, func(*jwt.Token) (any, error) { return pub, nil },
		jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(Issuer), jwt.WithAudience(Audience))
	if err != nil || !parsed.Valid || claims.Subject != "u1" || claims.Role != "staff" || parsed.Header["kid"] != "k1" {
		t.Fatalf("token did not verify: %v %+v", err, claims)
	}
	if keys := JWKS([]SigningKey{{KID: "k1", Private: priv}})["keys"]; len(keys) != 1 || keys[0].Crv != "Ed25519" || strings.Contains(keys[0].X, "=") {
		t.Fatalf("bad JWKS: %+v", keys)
	}
}

func TestValidateAddressDetails(t *testing.T) {
	base := Address{Label: "Home", Line: "100 Feet Road, Indiranagar", Lat: 12.97, Lng: 77.64}
	a := base
	a.House, a.ReceiverPhone = "  Flat 4B, Lake View  ", "+91 98450-12345"
	got, err := ValidateAddress(a)
	if err != nil || got.House != "Flat 4B, Lake View" || got.ReceiverPhone != "9845012345" {
		t.Fatalf("got %+v, %v", got, err)
	}
	// Limits are in characters: this landmark is 115 of them but 300+ bytes.
	hindi := base
	hindi.Landmark = strings.Repeat("मंदिर", 23)
	if _, err := ValidateAddress(hindi); err != nil {
		t.Fatalf("%d-character landmark refused: %v", utf8.RuneCountInString(hindi.Landmark), err)
	}
	var ve ValidationError
	hindi.Landmark += "मंदिर पास"
	if _, err := ValidateAddress(hindi); !errors.As(err, &ve) || ve.Field != "landmark" {
		t.Fatalf("want landmark error, got %v", err)
	}
	bad := base
	bad.ReceiverPhone = "12345"
	if _, err := ValidateAddress(bad); !errors.As(err, &ve) || ve.Field != "receiver_phone" {
		t.Fatalf("want receiver_phone error, got %v", err)
	}
}
