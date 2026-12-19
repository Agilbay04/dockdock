package docker

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestSDKTransportCloseCancelsActiveUnixRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	entered := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-r.Context().Done():
		case <-ctx.Done():
		}
	})}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(l) }()
	t.Cleanup(func() {
		cancel()
		server.Close()
		l.Close()
	})
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix://" + path}})
	if err != nil {
		t.Fatal(err)
	}
	var closeOnce sync.Once
	var closeErr error
	closeDone := make(chan struct{})
	startClose := func() {
		closeOnce.Do(func() { go func() { closeErr = tr.Close(); close(closeDone) }() })
	}
	done := make(chan error, 1)
	requestExited := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		server.Close()
		startClose()
		for name, ch := range map[string]<-chan struct{}{"request": requestExited, "transport close": closeDone} {
			select {
			case <-ch:
			case <-time.After(3 * time.Second):
				t.Errorf("cleanup: %s did not finish within 3s", name)
			}
		}
	})
	go func() {
		defer close(requestExited)
		req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/wait", nil)
		if err == nil {
			var resp *http.Response
			resp, err = tr.httpClient.Do(req)
			if resp != nil {
				resp.Body.Close()
			}
		}
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("request ended before reaching handler: %v", err)
	case err := <-serveDone:
		t.Fatalf("server stopped before request reached handler: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("request did not reach handler within 3s")
	}
	startClose()
	select {
	case <-closeDone:
		if closeErr != nil {
			t.Fatalf("closing transport: %v", closeErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("transport close did not return within 3s")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("request succeeded after transport close")
		}
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			t.Fatalf("request ended because its context expired, not because transport closed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("active request remained live 3s after transport close")
	}
}
