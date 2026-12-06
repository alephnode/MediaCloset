package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"mediacloset/api/internal/services"
)

const testJWTSecret = "test-jwt-secret"

func signJWT(t *testing.T, secret string, expiresAt time.Time) string {
	t.Helper()
	claims := &services.Claims{
		UserID: "user-1",
		Email:  "user@example.com",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "mediacloset",
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}
	return token
}

// userCapture is a handler that records the user JWTAuth put in the context.
type userCapture struct {
	called bool
	user   *UserInfo
	ok     bool
}

func (c *userCapture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.called = true
	c.user, c.ok = GetUserFromContext(r.Context())
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func TestJWTAuth(t *testing.T) {
	auth := services.NewAuthService(nil, nil, testJWTSecret, false)
	valid := signJWT(t, testJWTSecret, time.Now().Add(time.Hour))
	expired := signJWT(t, testJWTSecret, time.Now().Add(-time.Hour))
	wrongSecret := signJWT(t, "other-secret", time.Now().Add(time.Hour))

	tests := []struct {
		name     string
		method   string
		target   string
		header   string // Authorization header, if set
		wantUser bool
	}{
		{name: "no Authorization header continues unauthenticated", target: "/query"},
		{name: "valid Bearer token puts user in context", target: "/query", header: "Bearer " + valid, wantUser: true},
		{name: "raw token without Bearer prefix is ignored", target: "/query", header: valid},
		{name: "token query parameter is ignored", target: "/query?token=" + valid},
		{name: "token query parameter is ignored alongside an invalid header", target: "/query?token=" + valid, header: "Bearer garbage"},
		{name: "token query parameter is ignored alongside a raw header", target: "/query?token=" + valid, header: valid},
		{name: "Bearer with empty token continues unauthenticated", target: "/query", header: "Bearer "},
		{name: "Bearer without space continues unauthenticated", target: "/query", header: "Bearer"},
		{name: "Bearer glued to the token continues unauthenticated", target: "/query", header: "Bearer" + valid},
		{name: "lowercase bearer scheme is accepted", target: "/query", header: "bearer " + valid, wantUser: true},
		{name: "uppercase BEARER scheme is accepted", target: "/query", header: "BEARER " + valid, wantUser: true},
		{name: "other scheme with a valid token continues unauthenticated", target: "/query", header: "Token " + valid},
		{name: "Basic auth header continues unauthenticated", target: "/query", header: "Basic dXNlcjpwYXNz"},
		{name: "malformed token continues unauthenticated", target: "/query", header: "Bearer not.a.jwt"},
		{name: "expired token continues unauthenticated", target: "/query", header: "Bearer " + expired},
		{name: "token signed with another secret continues unauthenticated", target: "/query", header: "Bearer " + wrongSecret},
		{name: "health check skips token parsing", target: "/health", header: "Bearer " + valid},
		{name: "playground GET skips token parsing", target: "/", header: "Bearer " + valid},
		{name: "POST to root parses the token", method: http.MethodPost, target: "/", header: "Bearer " + valid, wantUser: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodPost
				if tt.target == "/" || tt.target == "/health" {
					method = http.MethodGet
				}
			}
			req := httptest.NewRequestWithContext(t.Context(), method, tt.target, nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}

			next := &userCapture{}
			rr := httptest.NewRecorder()
			JWTAuth(auth)(next).ServeHTTP(rr, req)

			// JWTAuth is permissive: it never rejects a request itself, even
			// for an invalid token. Resolvers enforce authentication.
			if !next.called {
				t.Fatal("next handler was not called")
			}
			if rr.Code != http.StatusOK {
				t.Errorf("status = %d, want %d", rr.Code, http.StatusOK)
			}

			if next.ok != tt.wantUser {
				t.Fatalf("user in context = %v, want %v", next.ok, tt.wantUser)
			}
			if tt.wantUser && (next.user.UserID != "user-1" || next.user.Email != "user@example.com") {
				t.Errorf("user = %+v, want user-1 <user@example.com>", next.user)
			}
		})
	}
}

func TestGetUserFromContext(t *testing.T) {
	if _, ok := GetUserFromContext(t.Context()); ok {
		t.Error("expected no user in an empty context")
	}

	ctx := context.WithValue(t.Context(), UserContextKey{}, "not a UserInfo")
	if _, ok := GetUserFromContext(ctx); ok {
		t.Error("expected no user when the context value has the wrong type")
	}

	ctx = context.WithValue(t.Context(), UserContextKey{}, UserInfo{UserID: "u", Email: "e"})
	user, ok := GetUserFromContext(ctx)
	if !ok || user.UserID != "u" || user.Email != "e" {
		t.Errorf("GetUserFromContext() = (%+v, %v), want (u, e)", user, ok)
	}
}
