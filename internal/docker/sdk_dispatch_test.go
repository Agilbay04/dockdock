package docker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKDispatchApprovedPause(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/containers/id/pause") {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	o := Operation{Draft: Draft{Kind: "container.pause", Resource: Resource{Kind: Containers, ID: "id", Target: "id", Key: "id"}}}
	o.seal = operationSeal(o)
	invalidated := false
	d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() { invalidated = true }}
	if _, handled, err := d.execute(context.Background(), o); !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if !called || !invalidated {
		t.Fatalf("called=%v invalidated=%v", called, invalidated)
	}
}
