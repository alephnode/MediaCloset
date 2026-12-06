package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string][]string
		want       string
	}{
		{
			name:       "no proxy headers falls back to RemoteAddr without port",
			remoteAddr: "127.0.0.1:54321",
			want:       "127.0.0.1",
		},
		{
			name:       "IPv6 RemoteAddr",
			remoteAddr: "[::1]:54321",
			want:       "::1",
		},
		{
			name:       "X-Real-IP set by Railway edge",
			remoteAddr: "100.64.0.2:443",
			headers:    map[string][]string{"X-Real-Ip": {"198.51.100.7"}},
			want:       "198.51.100.7",
		},
		{
			name:       "X-Real-IP wins over a forged X-Forwarded-For",
			remoteAddr: "100.64.0.2:443",
			headers: map[string][]string{
				"X-Real-Ip":       {"198.51.100.7"},
				"X-Forwarded-For": {"1.2.3.4"},
			},
			want: "198.51.100.7",
		},
		{
			name:       "single X-Forwarded-For entry",
			remoteAddr: "100.64.0.2:443",
			headers:    map[string][]string{"X-Forwarded-For": {"198.51.100.7"}},
			want:       "198.51.100.7",
		},
		{
			name:       "forged leftmost X-Forwarded-For is ignored",
			remoteAddr: "100.64.0.2:443",
			headers:    map[string][]string{"X-Forwarded-For": {"1.2.3.4, 5.6.7.8, 198.51.100.7"}},
			want:       "198.51.100.7",
		},
		{
			name:       "forged X-Forwarded-For in a separate header line is ignored",
			remoteAddr: "100.64.0.2:443",
			headers:    map[string][]string{"X-Forwarded-For": {"1.2.3.4", "198.51.100.7"}},
			want:       "198.51.100.7",
		},
		{
			name:       "invalid rightmost X-Forwarded-For falls back to RemoteAddr",
			remoteAddr: "127.0.0.1:54321",
			headers:    map[string][]string{"X-Forwarded-For": {"1.2.3.4, not-an-ip"}},
			want:       "127.0.0.1",
		},
		{
			name:       "invalid X-Real-IP is skipped",
			remoteAddr: "100.64.0.2:443",
			headers: map[string][]string{
				"X-Real-Ip":       {"garbage"},
				"X-Forwarded-For": {"198.51.100.7"},
			},
			want: "198.51.100.7",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), "POST", "/query", nil)
			req.RemoteAddr = tt.remoteAddr
			for k, vs := range tt.headers {
				for _, v := range vs {
					req.Header.Add(k, v)
				}
			}
			if got := ClientIP(req); got != tt.want {
				t.Errorf("ClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestClientIP_ForgedLeftmostDoesNotChangeIP(t *testing.T) {
	base := httptest.NewRequestWithContext(t.Context(), "POST", "/query", nil)
	base.RemoteAddr = "100.64.0.2:443"
	base.Header.Set("X-Forwarded-For", "198.51.100.7")

	forged := httptest.NewRequestWithContext(t.Context(), "POST", "/query", nil)
	forged.RemoteAddr = "100.64.0.2:443"
	forged.Header.Set("X-Forwarded-For", "10.9.9.9, 198.51.100.7")

	if ClientIP(base) != ClientIP(forged) {
		t.Errorf("forged leftmost entry changed IP: %q vs %q", ClientIP(base), ClientIP(forged))
	}
}

func TestClientIPMiddleware(t *testing.T) {
	var gotIP, gotRemoteAddr string
	handler := ClientIPMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotIP = ClientIP(r)
		gotRemoteAddr = r.RemoteAddr
	}))

	req := httptest.NewRequestWithContext(t.Context(), "POST", "/query", nil)
	req.RemoteAddr = "100.64.0.2:443"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if gotIP != "198.51.100.7" {
		t.Errorf("ClientIP() = %q, want %q", gotIP, "198.51.100.7")
	}
	if gotRemoteAddr != "198.51.100.7" {
		t.Errorf("RemoteAddr = %q, want %q (for request logging)", gotRemoteAddr, "198.51.100.7")
	}
	if req.RemoteAddr != "100.64.0.2:443" {
		t.Errorf("original request was mutated: %q", req.RemoteAddr)
	}
}
