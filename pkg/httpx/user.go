package httpx

import (
	"context"
	"net/http"

	"github.com/itsnjstyle27/squirtle/pkg/problem"
)

// Identity headers. The gateway validates the JWT, strips any copies a client
// sent, and sets these for upstream services. Services are reachable only on
// the internal network, so they trust them.
const (
	HeaderUserID    = "X-User-ID"
	HeaderUserRole  = "X-User-Role"
	HeaderUserEmail = "X-User-Email"
)

// Roles.
const (
	RoleCustomer = "customer"
	RoleStaff    = "staff"
)

// User is the authenticated caller.
type User struct {
	ID    string
	Role  string
	Email string
}

type userKey struct{}

// UserFrom returns the caller set by RequireUser, or the zero User.
func UserFrom(ctx context.Context) User {
	u, _ := ctx.Value(userKey{}).(User)
	return u
}

// RequireUser rejects requests without a user and stores the user in the context.
func RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := User{ID: r.Header.Get(HeaderUserID), Role: r.Header.Get(HeaderUserRole), Email: r.Header.Get(HeaderUserEmail)}
		if u.ID == "" {
			problem.Write(w, r, problem.New(http.StatusUnauthorized, "sign in required").WithType("unauthenticated"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
}

// RequireRole allows only callers with the given role (use after RequireUser).
func RequireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if UserFrom(r.Context()).Role != role {
				problem.Write(w, r, problem.New(http.StatusForbidden, "this action needs the "+role+" role").WithType("forbidden"))
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
}
