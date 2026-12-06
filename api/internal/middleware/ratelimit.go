package middleware

import (
	"log"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// defaultCleanupInterval is how often idle limiters are evicted.
	defaultCleanupInterval = 10 * time.Minute
	// defaultIdleTTL is how long a limiter may go unused before eviction.
	// A limiter idle this long has refilled its bucket, so dropping it is
	// equivalent to keeping it.
	defaultIdleTTL = 10 * time.Minute
)

// limiterEntry is a per-client token bucket plus its last use time.
type limiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter enforces per-client rate limits. Clients are keyed by user ID
// when the request carries a valid JWT (see JWTAuth), otherwise by client IP
// (see ClientIP). It must run after JWTAuth so the user is in the context.
type RateLimiter struct {
	limiters map[string]*limiterEntry
	mu       sync.Mutex
	rate     rate.Limit
	burst    int
	idleTTL  time.Duration

	cleanupOnce sync.Once
}

// NewRateLimiter creates a new rate limiter for API clients
// Default: 100 requests per minute (burst of 20)
func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		limiters: make(map[string]*limiterEntry),
		rate:     rate.Limit(100.0 / 60.0), // 100 requests per minute
		burst:    20,
		idleTTL:  defaultIdleTTL,
	}
}

// getLimiter gets or creates the rate limiter for a client key and marks it used.
func (rl *RateLimiter) getLimiter(key string, now time.Time) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if rl.limiters == nil {
		rl.limiters = make(map[string]*limiterEntry)
	}

	entry, exists := rl.limiters[key]
	if !exists {
		entry = &limiterEntry{limiter: rate.NewLimiter(rl.rate, rl.burst)}
		rl.limiters[key] = entry
	}
	entry.lastSeen = now

	return entry.limiter
}

// rateLimitKey returns the key requests are limited by: the authenticated
// user ID if present, otherwise the client IP.
func rateLimitKey(r *http.Request) string {
	if user, ok := GetUserFromContext(r.Context()); ok && user.UserID != "" {
		return "user:" + user.UserID
	}
	return "ip:" + ClientIP(r)
}

// Middleware returns a middleware that enforces rate limiting per user or IP
func (rl *RateLimiter) Middleware() func(http.Handler) http.Handler {
	// Start cleanup goroutine to remove idle limiters
	rl.cleanupOnce.Do(func() { go rl.cleanup(defaultCleanupInterval) })

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip rate limiting for health check
			if r.URL.Path == "/health" {
				next.ServeHTTP(w, r)
				return
			}

			key := rateLimitKey(r)
			if !rl.getLimiter(key, time.Now()).Allow() {
				log.Printf("[RateLimit] Rate limit exceeded for %q", key) //nolint:gosec // G706: user input is %q-quoted, which escapes CR/LF
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":"Rate limit exceeded. Maximum 100 requests per minute."}`))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// cleanup periodically removes idle limiters to prevent unbounded memory growth
func (rl *RateLimiter) cleanup(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for now := range ticker.C {
		rl.evictIdle(now)
	}
}

// evictIdle removes limiters not used within idleTTL of now and returns how
// many were removed.
func (rl *RateLimiter) evictIdle(now time.Time) int {
	ttl := rl.idleTTL
	if ttl <= 0 {
		ttl = defaultIdleTTL
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()

	removed := 0
	for key, entry := range rl.limiters {
		if now.Sub(entry.lastSeen) > ttl {
			delete(rl.limiters, key)
			removed++
		}
	}
	return removed
}
