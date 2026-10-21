package domain

import (
	"crypto/ed25519"
	"encoding/base64"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// JWT settings shared with the gateway, which verifies what identity signs.
const (
	Issuer   = "squirtle-identity"
	Audience = "squirtle"
)

// SigningKey is one Ed25519 key pair.
type SigningKey struct {
	KID     string
	Private ed25519.PrivateKey
}

// Claims are the JWT claims identity issues.
type Claims struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	jwt.RegisteredClaims
}

// IssueToken signs an access token for u with key.
func IssueToken(key SigningKey, u User, now time.Time, ttl time.Duration) (string, error) {
	claims := Claims{
		Email: u.Email,
		Role:  u.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			Issuer:    Issuer,
			Audience:  jwt.ClaimStrings{Audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	tok.Header["kid"] = key.KID
	return tok.SignedString(key.Private)
}

// JWK is one public key in a JWKS document (RFC 8037 OKP key).
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	Kid string `json:"kid"`
	X   string `json:"x"`
	Alg string `json:"alg"`
	Use string `json:"use"`
}

// JWKS builds the public key set for keys.
func JWKS(keys []SigningKey) map[string][]JWK {
	out := make([]JWK, 0, len(keys))
	for _, k := range keys {
		pub, _ := k.Private.Public().(ed25519.PublicKey)
		out = append(out, JWK{
			Kty: "OKP", Crv: "Ed25519", Kid: k.KID, Alg: "EdDSA", Use: "sig",
			X: base64.RawURLEncoding.EncodeToString(pub),
		})
	}
	return map[string][]JWK{"keys": out}
}
