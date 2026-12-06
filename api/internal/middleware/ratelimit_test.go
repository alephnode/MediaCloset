package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// newTestLimiter creates a limiter with custom limits for tests.
func newTestLimiter(r rate.Limit, burst int) *RateLimiter {
	return &RateLimiter{
		limiters: make(map[string]*limiterEntry),
		rate:     r,
		burst:    burst,
		idleTTL:  defaultIdleTTL,
	}
}

// requestFromIP builds a /query request that arrived from the given IP.
func requestFromIP(ip string) *http.Request {
	req := httptest.NewRequestWithContext(context.Background(), "POST", "/query", nil)
	req.RemoteAddr = ip + ":12345"
	return req
}

// withUser attaches an authenticated user to the request, as JWTAuth does.
func withUser(req *http.Request, userID string) *http.Request {
	ctx := context.WithValue(req.Context(), UserContextKey{}, UserInfo{UserID: userID, Email: userID + "@example.com"})
	return req.WithContext(ctx)
}

func serve(handler http.Handler, req *http.Request) int {
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr.Code
}

func TestRateLimiter(t *testing.T) {
	// Create a test handler that just returns 200 OK
	testHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})

	t.Run("Health endpoint bypasses rate limiting", func(t *testing.T) {
		rl := newTestLimiter(rate.Limit(1.0), 1)
		handler := rl.Middleware()(testHandler)

		for i := 0; i < 30; i++ {
			req := httptest.NewRequestWithContext(t.Context(), "GET", "/health", nil)
			if code := serve(handler, req); code != http.StatusOK {
				t.Errorf("Request %d: Expected status 200, got %d", i, code)
			}
		}
	})

	t.Run("Rate limit enforced per IP", func(t *testing.T) {
		rl := newTestLimiter(rate.Limit(1.0), 2)
		handler := rl.Middleware()(testHandler)

		// First 2 requests should succeed (burst capacity)
		for i := 0; i < 2; i++ {
			if code := serve(handler, requestFromIP("203.0.113.1")); code != http.StatusOK {
				t.Errorf("Request %d: Expected status 200, got %d", i, code)
			}
		}

		// Next request should be rate limited
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, requestFromIP("203.0.113.1"))
		if rr.Code != http.StatusTooManyRequests {
			t.Errorf("Expected status 429, got %d", rr.Code)
		}

		expectedBody := `{"error":"Rate limit exceeded. Maximum 100 requests per minute."}`
		if rr.Body.String() != expectedBody {
			t.Errorf("Expected body %q, got %q", expectedBody, rr.Body.String())
		}
	})

	t.Run("Shared API key does not share a bucket", func(t *testing.T) {
		rl := newTestLimiter(rate.Limit(1.0), 1)
		handler := rl.Middleware()(testHandler)

		req1 := requestFromIP("203.0.113.1")
		req1.Header.Set("X-API-Key", "shared-key")
		req2 := requestFromIP("203.0.113.2")
		req2.Header.Set("X-API-Key", "shared-key")

		if code := serve(handler, req1); code != http.StatusOK {
			t.Fatalf("Expected first client to succeed, got %d", code)
		}
		if code := serve(handler, req2); code != http.StatusOK {
			t.Fatalf("Expected second client with same API key to succeed, got %d", code)
		}
	})

	t.Run("Different IPs have separate rate limits", func(t *testing.T) {
		rl := newTestLimiter(rate.Limit(1.0), 1)
		handler := rl.Middleware()(testHandler)

		if code := serve(handler, requestFromIP("203.0.113.1")); code != http.StatusOK {
			t.Errorf("Expected IP 1 first request to succeed, got %d", code)
		}
		if code := serve(handler, requestFromIP("203.0.113.2")); code != http.StatusOK {
			t.Errorf("Expected IP 2 first request to succeed, got %d", code)
		}
		if code := serve(handler, requestFromIP("203.0.113.1")); code != http.StatusTooManyRequests {
			t.Errorf("Expected IP 1 second request to be rate limited, got %d", code)
		}
	})

	t.Run("Different users have separate rate limits", func(t *testing.T) {
		rl := newTestLimiter(rate.Limit(1.0), 1)
		handler := rl.Middleware()(testHandler)

		// Both users share an IP (e.g. same NAT); they're keyed by user ID
		if code := serve(handler, withUser(requestFromIP("203.0.113.1"), "user-a")); code != http.StatusOK {
			t.Errorf("Expected user A first request to succeed, got %d", code)
		}
		if code := serve(handler, withUser(requestFromIP("203.0.113.1"), "user-b")); code != http.StatusOK {
			t.Errorf("Expected user B first request to succeed, got %d", code)
		}
		if code := serve(handler, withUser(requestFromIP("203.0.113.1"), "user-a")); code != http.StatusTooManyRequests {
			t.Errorf("Expected user A second request to be rate limited, got %d", code)
		}
	})

	t.Run("Authenticated user keyed by user ID, not IP", func(t *testing.T) {
		rl := newTestLimiter(rate.Limit(1.0), 1)
		handler := rl.Middleware()(testHandler)

		if code := serve(handler, withUser(requestFromIP("203.0.113.1"), "user-a")); code != http.StatusOK {
			t.Fatalf("Expected first request to succeed, got %d", code)
		}
		// Same user from a different IP is still limited
		if code := serve(handler, withUser(requestFromIP("203.0.113.9"), "user-a")); code != http.StatusTooManyRequests {
			t.Errorf("Expected same user from another IP to be rate limited, got %d", code)
		}
		// An anonymous request from the first IP has its own bucket
		if code := serve(handler, requestFromIP("203.0.113.1")); code != http.StatusOK {
			t.Errorf("Expected anonymous request to succeed, got %d", code)
		}
	})

	t.Run("Rate limit refills over time", func(t *testing.T) {
		rl := newTestLimiter(rate.Limit(10.0), 1) // 10 requests per second, burst 1
		handler := rl.Middleware()(testHandler)

		if code := serve(handler, requestFromIP("203.0.113.1")); code != http.StatusOK {
			t.Errorf("First request: Expected status 200, got %d", code)
		}
		if code := serve(handler, requestFromIP("203.0.113.1")); code != http.StatusTooManyRequests {
			t.Errorf("Second request: Expected status 429, got %d", code)
		}

		// Wait for token to refill (100ms at 10 req/sec)
		time.Sleep(150 * time.Millisecond)

		if code := serve(handler, requestFromIP("203.0.113.1")); code != http.StatusOK {
			t.Errorf("Third request after wait: Expected status 200, got %d", code)
		}
	})
}

func TestRateLimiter_EvictIdle(t *testing.T) {
	rl := newTestLimiter(rate.Limit(1.0), 1)
	rl.idleTTL = time.Minute

	start := time.Now()
	rl.getLimiter("ip:203.0.113.1", start)
	rl.getLimiter("ip:203.0.113.2", start.Add(50*time.Second))

	if removed := rl.evictIdle(start.Add(30 * time.Second)); removed != 0 {
		t.Fatalf("Expected no evictions before TTL, got %d", removed)
	}

	removed := rl.evictIdle(start.Add(90 * time.Second))
	if removed != 1 {
		t.Fatalf("Expected 1 eviction, got %d", removed)
	}
	if _, ok := rl.limiters["ip:203.0.113.1"]; ok {
		t.Error("Expected idle limiter to be evicted")
	}
	if _, ok := rl.limiters["ip:203.0.113.2"]; !ok {
		t.Error("Expected recently used limiter to be kept")
	}

	if removed := rl.evictIdle(start.Add(10 * time.Minute)); removed != 1 {
		t.Fatalf("Expected remaining limiter to be evicted, got %d", removed)
	}
	if len(rl.limiters) != 0 {
		t.Errorf("Expected no limiters left, got %d", len(rl.limiters))
	}
}
