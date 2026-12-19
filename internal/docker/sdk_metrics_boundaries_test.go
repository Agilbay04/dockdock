package docker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSDKMetricsBoundaries(t *testing.T) {
	for _, kind := range []string{"stats", "disk"} {
		t.Run(kind, func(t *testing.T) {
			for _, mode := range []string{"oversize", "malformed", "cancel"} {
				t.Run(mode, func(t *testing.T) {
					started := make(chan struct{}, 1)
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if r.URL.Path == "/_ping" {
							w.Header().Set("API-Version", "1.45")
							fmt.Fprint(w, "OK")
							return
						}
						switch mode {
						case "oversize":
							fmt.Fprint(w, `{"padding":"`+strings.Repeat("x", OutputLimit+1)+`"}`)
						case "malformed":
							fmt.Fprint(w, "{")
						case "cancel":
							started <- struct{}{}
							<-r.Context().Done()
						}
					}))
					defer server.Close()
					a, err := newSDKAdapter(server.URL, server.Client())
					if err != nil {
						t.Fatal(err)
					}
					defer a.Close()
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					done := make(chan error, 1)
					go func() {
						if kind == "stats" {
							_, err = a.stats(ctx, Resource{Kind: Containers, Target: "id"})
						} else {
							_, err = a.diskUsage(ctx)
						}
						done <- err
					}()
					if mode == "cancel" {
						select {
						case <-started:
							cancel()
						case <-time.After(5 * time.Second):
							t.Fatal("request did not start")
						}
					}
					select {
					case err := <-done:
						if err == nil {
							t.Fatal("expected error")
						}
						if mode == "oversize" && !errors.Is(err, ErrOutputLimit) {
							t.Fatalf("wrong error: %v", err)
						}
						if mode == "cancel" && !errors.Is(err, context.Canceled) {
							t.Fatalf("wrong error: %v", err)
						}
					case <-time.After(5 * time.Second):
						t.Fatal("request did not stop")
					}
				})
			}
		})
	}
}

func TestSDKStatsRejectsOtherKinds(t *testing.T) {
	a := &sdkAdapter{}
	if _, err := a.stats(context.Background(), Resource{Kind: Images}); err == nil {
		t.Fatal("accepted non-container")
	}
}
