package middleware

import (
	"context"
	"log"
	"net/http"
	"strings"

	"mediacloset/api/internal/services"
)

// UserContextKey is the key used to store user info in the request context
type UserContextKey struct{}

// UserInfo contains user information from the JWT token
type UserInfo struct {
	UserID string
	Email  string
}

// JWTAuth validates JWT tokens and extracts user information (if present)
// This middleware is permissive - it doesn't require auth, but extracts it if provided
// Individual resolvers will enforce authentication as needed
func JWTAuth(authService *services.AuthService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Allow health check without authentication
			if r.URL.Path == "/health" {
				next.ServeHTTP(w, r)
				return
			}

			// Allow GraphQL playground in development without auth
			if r.URL.Path == "/" && r.Method == "GET" {
				next.ServeHTTP(w, r)
				return
			}

			// The token is only read from an "Authorization: Bearer <token>"
			// header. Tokens in URLs end up in logs, so there is no query
			// parameter fallback.
			tokenString, ok := bearerToken(r.Header.Get("Authorization"))

			// If no token provided, continue without authentication
			// Individual resolvers will check for auth as needed
			if !ok {
				next.ServeHTTP(w, r)
				return
			}

			// Validate token
			userID, email, err := authService.ValidateToken(tokenString)
			if err != nil {
				// Invalid token, but continue anyway - resolver will handle auth errors
				log.Printf("[JWT Auth] Invalid token for %s %q: %v", r.Method, r.URL.Path, err) //nolint:gosec // G706: user input is %q-quoted, which escapes CR/LF
				next.ServeHTTP(w, r)
				return
			}

			// Add user info to context
			ctx := context.WithValue(r.Context(), UserContextKey{}, UserInfo{
				UserID: userID,
				Email:  email,
			})

			// Continue with authenticated request
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// bearerToken returns the token from an Authorization header of the form
// "Bearer <token>". The scheme is case-insensitive (RFC 9110); anything else,
// including a raw token with no scheme, yields no token.
func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

// GetUserFromContext extracts user information from the request context
func GetUserFromContext(ctx context.Context) (*UserInfo, bool) {
	userInfo, ok := ctx.Value(UserContextKey{}).(UserInfo)
	if !ok {
		return nil, false
	}
	return &userInfo, true
}
