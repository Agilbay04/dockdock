package docker

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"testing"
)

// The production executor must not invoke the CLI for an Engine list.
func TestSDKFacadeListUsesPinnedUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix sockets are not a supported Docker transport on Windows")
	}
	path := filepath.Join(t.TempDir(), "engine.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close(); _ = listener.Close() })
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "docker-must-not-run")}, Endpoint: Endpoint{Host: "unix://" + path}}
	if _, err := d.ListBase(context.Background(), Containers); err != nil {
		t.Fatalf("engine list must use SDK, not Docker CLI: %v", err)
	}
}
