package docker

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSDKFacadeDoesNotFallbackWhenSocketFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket")
	}
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "missing")}, Endpoint: Endpoint{Host: "unix://" + filepath.Join(t.TempDir(), "missing.sock")}}
	if _, err := d.ListBase(context.Background(), Containers); err == nil {
		t.Fatal("expected SDK connection failure")
	}
}

func TestSDKFacadeUsesReplacementEndpoint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket")
	}
	makeServer := func(name string) string {
		p := filepath.Join(t.TempDir(), "engine.sock")
		l, err := net.Listen("unix", p)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"Id":"` + name + `","Names":["/` + name + `"]}]`))
		})}
		go srv.Serve(l)
		t.Cleanup(func() { _ = srv.Close(); _ = l.Close() })
		return "unix://" + p
	}
	first, second := makeServer("first"), makeServer("second")
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "missing")}, Endpoint: Endpoint{Host: first}}
	rows, err := d.ListBase(context.Background(), Containers)
	if err != nil || len(rows) != 1 || rows[0].ID != "first" {
		t.Fatalf("first: %v %v", rows, err)
	}
	d.Endpoint = Endpoint{Host: second}
	rows, err = d.ListBase(context.Background(), Containers)
	if err != nil || len(rows) != 1 || rows[0].ID != "second" {
		t.Fatalf("second: %v %v", rows, err)
	}
}
