package docker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSDKDispatchInvalidatesOnDaemonError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		http.Error(w, "failed", http.StatusInternalServerError)
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	o := Operation{Draft: Draft{Kind: "container.pause", Resource: Resource{ID: "id"}}}
	o.seal = operationSeal(o)
	n := 0
	d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() { n++ }}
	_, handled, err := d.execute(context.Background(), o)
	if !handled || err == nil || n != 1 {
		t.Fatalf("handled=%v err=%v invalidations=%d", handled, err, n)
	}
}
