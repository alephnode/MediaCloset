package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestRun_GracefulShutdownCompletesInFlightRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = w.Write([]byte("done"))
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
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
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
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
	if conn, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second); err == nil {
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
