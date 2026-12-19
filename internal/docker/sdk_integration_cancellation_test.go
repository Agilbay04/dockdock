package docker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// This checks only the low-level adapter's context propagation, not the
// currently unwired approval/dispatch integration.
func TestSDKIntegrationAdapterHonorsActionDeadline(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		close(started)
		<-release
	}))
	defer server.Close()
	defer close(release)
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	err = a.containerAction(ctx, "start", "abc", "")
	select {
	case <-started:
	default:
		t.Fatal("action did not reach mock daemon")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want deadline exceeded", err)
	}
}
