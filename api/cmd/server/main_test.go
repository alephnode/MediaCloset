package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRun_GracefulShutdownCompletesInFlightRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = w.Write([]byte("done"))
	})

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runErr := make(chan error, 1)
	go func() { runErr <- run(ctx, newHTTPServer(h), ln, 5*time.Second) }()

	type result struct {
		body string
		err  error
	}
	respCh := make(chan result, 1)
	go func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/", nil)
		if err != nil {
			respCh <- result{err: err}
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			respCh <- result{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		respCh <- result{body: string(b), err: err}
	}()

	<-started
	cancel() // simulate SIGTERM while the request is in flight

	// Shutdown must wait for the in-flight request rather than returning.
	select {
	case err := <-runErr:
		t.Fatalf("run returned before in-flight request finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	// New connections are refused once shutdown has started.
	if conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", ln.Addr().String()); err == nil {
		_ = conn.Close()
		t.Error("expected listener to be closed after shutdown started")
	}

	close(release)

	select {
	case r := <-respCh:
		if r.err != nil {
			t.Fatalf("in-flight request failed: %v", r.err)
		}
		if r.body != "done" {
			t.Fatalf("body = %q, want %q", r.body, "done")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request did not complete")
	}

	select {
	case err := <-runErr:
		if err != nil {
			t.Fatalf("run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after shutdown")
	}
}

func TestNewHTTPServer_Timeouts(t *testing.T) {
	srv := newHTTPServer(http.NotFoundHandler())
	if srv.ReadHeaderTimeout == 0 || srv.ReadTimeout == 0 || srv.IdleTimeout == 0 {
		t.Errorf("expected read/header/idle timeouts to be set: %+v", srv)
	}
	if srv.WriteTimeout <= requestTimeout {
		t.Errorf("WriteTimeout %v must exceed requestTimeout %v so the timeout middleware can respond", srv.WriteTimeout, requestTimeout)
	}
}

func TestHealthHandler_ReportsVersion(t *testing.T) {
	rec := httptest.NewRecorder()
	healthHandler("abc123", time.Now().Add(-5*time.Second))(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var got healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	if got.Status != "ok" || got.Version != "abc123" || got.Uptime < 5 {
		t.Errorf("got %+v, want status ok, version abc123, uptime >= 5", got)
	}
}
