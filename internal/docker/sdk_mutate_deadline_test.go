package docker

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type mutateDeadlineRequest struct {
	path string
	ctx  context.Context
}

type mutateDeadlineTransport struct {
	base     http.RoundTripper
	mu       sync.Mutex
	requests []mutateDeadlineRequest
}

func (r *mutateDeadlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.requests = append(r.requests, mutateDeadlineRequest{req.URL.Path, req.Context()})
	r.mu.Unlock()
	return r.base.RoundTrip(req)
}

// Keep the production Process facade, SDK adapter and socket transport. Only
// observe request contexts locally: HTTP does not transmit context deadlines.
func newMutateDeadlineFixture(t *testing.T, handler http.HandlerFunc) (Docker, *mutateDeadlineTransport) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("owned Unix socket fixture")
	}
	// t.TempDir includes the test name, which can exceed Unix socket limits.
	dir, err := os.MkdirTemp("", "dd-mut-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "e.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.47")
			return
		}
		handler(w, req)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "must-not-run")}, Endpoint: Endpoint{Host: "unix://" + socket}, reads: &readState{}}
	transport, err := newSDKTransport(d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close() })
	recorder := &mutateDeadlineTransport{base: transport}
	adapter, err := newSDKAdapter(transport.host, &http.Client{Transport: recorder})
	if err != nil {
		t.Fatal(err)
	}
	d.sdk = &sdkSession{endpoint: d.Endpoint, adapter: adapter}
	t.Cleanup(func() { _ = d.Close() })
	return d, recorder
}

func TestSDKMutateDefaultDeadlineCoversInspectionAndMutation(t *testing.T) {
	for _, parentBudget := range []time.Duration{0, time.Minute} {
		t.Run(parentBudget.String(), func(t *testing.T) {
			d, recorder := newMutateDeadlineFixture(t, func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if req.Method == http.MethodGet {
					_, _ = w.Write([]byte(`{"Id":"sha256:approved"}`))
				} else {
					_, _ = w.Write([]byte(`[]`))
				}
			})
			a, err := NewAction("remove", Resource{Kind: Images, ID: "sha256:approved", Target: "example.test/demo:v1", Name: "demo"}, d.Endpoint.Identity())
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if parentBudget != 0 {
				var deadlineCancel context.CancelFunc
				ctx, deadlineCancel = context.WithTimeout(ctx, parentBudget)
				defer deadlineCancel()
			}
			before := time.Now()
			if err := d.Mutate(ctx, a); err != nil {
				t.Fatal(err)
			}
			after := time.Now()
			recorder.mu.Lock()
			defer recorder.mu.Unlock()
			var deadline time.Time
			var paths []string
			for _, req := range recorder.requests {
				if req.path == "/_ping" {
					continue
				}
				paths = append(paths, req.path)
				got, ok := req.ctx.Deadline()
				if !ok {
					t.Fatalf("SDK Mutate request %s has no default deadline", req.path)
				}
				if got.Before(before.Add(15*time.Second)) || got.After(after.Add(15*time.Second)) {
					t.Fatalf("deadline %v is not the operation's 15s default (start %v..%v)", got, before, after)
				}
				if !deadline.IsZero() && !got.Equal(deadline) {
					t.Fatalf("operation budget reset: %v != %v", got, deadline)
				}
				deadline = got
				if req.ctx.Err() != context.Canceled {
					t.Fatalf("completed operation context not released: %v", req.ctx.Err())
				}
			}
			if len(paths) != 2 || !strings.HasSuffix(paths[0], "/json") || !strings.HasSuffix(paths[1], "/images/"+a.Resource.Target) {
				t.Fatalf("expected inspection then exact-tag removal, got %v", paths)
			}
		})
	}
}
