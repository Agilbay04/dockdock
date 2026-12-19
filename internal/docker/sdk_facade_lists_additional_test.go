package docker

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSDKFacadeAllEngineListsUseSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket")
	}
	path := filepath.Join(t.TempDir(), "engine.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/volumes") {
			_, _ = w.Write([]byte(`{"Volumes":[],"Warnings":[]}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close(); _ = listener.Close() })
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "must-not-run")}, Endpoint: Endpoint{Host: "unix://" + path}}
	for _, section := range []Section{Images, Volumes, Networks} {
		if _, err := d.ListBase(context.Background(), section); err != nil {
			t.Errorf("%v: %v", section, err)
		}
	}
}
