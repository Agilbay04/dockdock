package docker

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestSDKMutateStallsRespectCallerAndReconcileCache(t *testing.T) {
	for _, stage := range []string{"inspection", "mutation"} {
		for _, mode := range []string{"cancel", "deadline"} {
			t.Run(stage+"/"+mode, func(t *testing.T) {
				started, disconnected := make(chan struct{}), make(chan struct{})
				d, recorder := newMutateDeadlineFixture(t, func(w http.ResponseWriter, req *http.Request) {
					if req.Method == http.MethodGet && stage != "inspection" {
						w.Header().Set("Content-Type", "application/json")
						_, _ = w.Write([]byte(`{"Id":"sha256:approved"}`))
						return
					}
					close(started)
					<-req.Context().Done()
					close(disconnected)
				})
				flightCtx, flightCancel := context.WithCancel(context.Background())
				defer flightCancel()
				d.reads.meta = map[string]containerMetadata{"old": {ID: "old"}}
				d.reads.baseIDs = []string{"old"}
				d.reads.flight = &readFlight{cancel: flightCancel}
				a, err := NewAction("remove", Resource{Kind: Images, ID: "sha256:approved", Target: "example.test/demo:v1", Name: "demo"}, d.Endpoint.Identity())
				if err != nil {
					t.Fatal(err)
				}
				var ctx context.Context
				var cancel context.CancelFunc
				wantErr := context.Canceled
				if mode == "deadline" {
					ctx, cancel = context.WithTimeout(context.Background(), time.Second)
					wantErr = context.DeadlineExceeded
				} else {
					ctx, cancel = context.WithCancel(context.Background())
				}
				defer cancel()
				result := make(chan error, 1)
				go func() { result <- d.Mutate(ctx, a) }()
				select {
				case <-started:
				case <-time.After(5 * time.Second):
					t.Fatal("request never reached stalling fixture")
				}
				if mode == "cancel" {
					cancel()
				}
				select {
				case err := <-result:
					if !errors.Is(err, wantErr) {
						t.Fatalf("got %v, want %v", err, wantErr)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("stalled SDK Mutate did not stop")
				}
				select {
				case <-disconnected:
				case <-time.After(5 * time.Second):
					t.Fatal("server did not observe cancellation")
				}
				recorder.mu.Lock()
				defer recorder.mu.Unlock()
				var paths []string
				for _, req := range recorder.requests {
					if req.path == "/_ping" {
						continue
					}
					paths = append(paths, req.path)
					deadline, ok := req.ctx.Deadline()
					if !ok {
						t.Fatalf("stalled request %s has no default deadline", req.path)
					}
					if mode == "deadline" {
						want, _ := ctx.Deadline()
						if !deadline.Equal(want) {
							t.Fatalf("caller deadline changed: got %v want %v", deadline, want)
						}
					}
				}
				wantRequests := 1
				if stage == "mutation" {
					wantRequests = 2
				}
				if len(paths) != wantRequests {
					t.Fatalf("unexpected dispatch after %s: %v", stage, paths)
				}
				d.reads.mu.Lock()
				defer d.reads.mu.Unlock()
				if stage == "mutation" {
					if d.reads.meta != nil || d.reads.baseIDs != nil || d.reads.generation != 1 || !d.reads.flight.invalid || flightCtx.Err() != context.Canceled {
						t.Fatal("uncertain mutation retained cached data or allowed stale in-flight publication")
					}
				} else if d.reads.generation != 0 {
					t.Fatal("inspection-only cancellation dispatched cache reconciliation")
				}
			})
		}
	}
}
