package docker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKDispatchPull(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		called = true
		if !strings.HasSuffix(r.URL.Path, "/images/create") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Write([]byte(`{"status":"done"}`))
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	o := Operation{Draft: Draft{Kind: "image.pull", Values: map[string]string{"reference": "example.com/demo:v1"}}}
	o.seal = operationSeal(o)
	invalidated := false
	d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() { invalidated = true }}
	_, handled, err := d.execute(context.Background(), o)
	if !handled || err != nil || !called || !invalidated {
		t.Fatalf("handled=%v err=%v called=%v invalidated=%v", handled, err, called, invalidated)
	}
}
