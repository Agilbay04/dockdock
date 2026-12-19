package docker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKHistoryUsesApprovedIDAfterReferenceMoves(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		called = true
		if !strings.HasSuffix(r.URL.Path, "/images/sha256:approved/history") {
			t.Errorf("history used mutable reference: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	o := Operation{Draft: Draft{Kind: "image.history", Resource: Resource{ID: "sha256:approved", Target: "demo:v1"}}}
	o.seal = operationSeal(o)
	d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() {}}
	_, handled, err := d.execute(context.Background(), o)
	if !handled || err != nil || !called {
		t.Fatalf("handled=%v called=%v err=%v", handled, called, err)
	}
}

func TestSDKTagUsesApprovedIDAfterReferenceMoves(t *testing.T) {
	moved := false
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		called = true
		if !moved || !strings.HasSuffix(r.URL.Path, "/images/sha256:approved/tag") {
			t.Errorf("tag used mutable reference after binding changed: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	o := Operation{Draft: Draft{Kind: "image.tag", Resource: Resource{ID: "sha256:approved", Target: "demo:v1"}, Values: map[string]string{"reference": "demo:v2"}}}
	o.seal = operationSeal(o)
	d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { moved = true; return nil }, invalidate: func() {}}
	_, handled, err := d.execute(context.Background(), o)
	if !handled || err != nil || !called {
		t.Fatalf("handled=%v called=%v err=%v", handled, called, err)
	}
}
