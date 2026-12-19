package docker

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
)

func TestSDKSessionReusesConnectionsAcrossCopiesAndCloses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket")
	}
	dir, err := os.MkdirTemp("", "sdk-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "engine.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var conns atomic.Int32
	srv := &http.Server{ConnState: func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})}
	go srv.Serve(l)
	t.Cleanup(func() { _ = srv.Close() })
	d := Docker{Exec: Process{Path: "must-not-run"}, Endpoint: Endpoint{Host: "unix://" + path}, sdk: &sdkSession{}}
	copyD := d
	for _, x := range []Docker{d, copyD} {
		if _, err := x.ListBase(context.Background(), Containers); err != nil {
			t.Fatal(err)
		}
	}
	if n := conns.Load(); n != 1 {
		t.Fatalf("connections = %d; want reuse", n)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := copyD.ListBase(context.Background(), Containers); err == nil {
		t.Fatal("closed session accepted request")
	}
}
