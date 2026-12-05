package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
)

// clientIPContextKey is the context key under which ClientIPMiddleware stores
// the resolved client IP.
type clientIPContextKey struct{}

// ClientIP returns the IP address of the client that made the request.
//
// The API is only reachable through Railway's edge proxy (apart from local
// calls on localhost), so the client IP is taken from headers the edge sets:
//
//  1. X-Real-IP: Railway documents this header as "for identifying client's
//     remote IP" and sets it at the edge
//     (https://docs.railway.com/networking/public-networking/specs-and-limits).
//  2. The rightmost X-Forwarded-For entry: the hop appended by the proxy in
//     front of us. The leftmost entries are supplied by the client and are
//     never trusted.
//  3. RemoteAddr with the port stripped (local runs without a proxy).
//
// If ClientIPMiddleware already resolved the IP, the stored value is returned.
func ClientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientIPContextKey{}).(string); ok && ip != "" {
		return ip
	}
	return resolveClientIP(r)
}

func resolveClientIP(r *http.Request) string {
	if ip := parseIP(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}

	if ip := rightmostForwardedFor(r.Header.Values("X-Forwarded-For")); ip != "" {
		return ip
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		// RemoteAddr without a port
		host = r.RemoteAddr
	}
	if ip := parseIP(host); ip != "" {
		return ip
	}
	return host
}

// rightmostForwardedFor returns the last valid IP of the combined
// X-Forwarded-For header values, or "" if the last entry isn't a valid IP.
// Only the last entry is considered: everything to its left may be forged.
func rightmostForwardedFor(values []string) string {
	if len(values) == 0 {
		return ""
	}
	last := values[len(values)-1]
	parts := strings.Split(last, ",")
	return parseIP(parts[len(parts)-1])
}

// parseIP trims and validates an IP address, returning its canonical form or "".
func parseIP(s string) string {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return ""
	}
	return ip.String()
}

// ClientIPMiddleware resolves the client IP once per request, stores it in the
// request context for ClientIP, and sets RemoteAddr to it so request logging
// (chi's middleware.Logger) records the real client rather than the proxy.
// It replaces chi's middleware.RealIP, which trusts the leftmost,
// client-controlled X-Forwarded-For value.
func ClientIPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := resolveClientIP(r)
		if ip != "" {
			r = r.WithContext(context.WithValue(r.Context(), clientIPContextKey{}, ip))
			r.RemoteAddr = ip
		}
		next.ServeHTTP(w, r)
	})
}
