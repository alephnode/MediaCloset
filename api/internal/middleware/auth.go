// Package middleware provides the HTTP middleware for auth, client IP and rate limiting.
package middleware

import (
	"crypto/subtle"
	"log"
	"net/http"
)

// APIKeyAuth validates the X-API-Key header against the configured API key.
// The comparison is exact (case-sensitive) and constant-time.
//
// GET /health is always open. In development mode, GET / (the GraphQL
// playground page) is also open; every other request, including /query,
// requires the key in both modes so local runs behave like production.
func APIKeyAuth(apiKey string, isDevelopment bool) func(http.Handler) http.Handler {
	expected := []byte(apiKey)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Allow health check without authentication
			if r.URL.Path == "/health" {
				next.ServeHTTP(w, r)
				return
			}

			// In development, serve the playground page without a key. The
			// playground's own requests to /query still need X-API-Key.
			if isDevelopment && r.Method == http.MethodGet && r.URL.Path == "/" {
				next.ServeHTTP(w, r)
				return
			}

			providedKey := r.Header.Get("X-API-Key")
			if providedKey == "" {
				log.Printf("[API Key Auth] Missing X-API-Key header for %s %q", r.Method, r.URL.Path) //nolint:gosec // G706: user input is %q-quoted, which escapes CR/LF
				http.Error(w, `{"error":"Missing X-API-Key header"}`, http.StatusUnauthorized)
				return
			}

			if len(expected) == 0 || subtle.ConstantTimeCompare([]byte(providedKey), expected) != 1 {
				log.Printf("[API Key Auth] Invalid API key for %s %q", r.Method, r.URL.Path) //nolint:gosec // G706: user input is %q-quoted, which escapes CR/LF
				http.Error(w, `{"error":"Invalid API key"}`, http.StatusUnauthorized)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
