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

func TestSDKFacadeDetailUsesSocketAndWhitelists(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket")
	}
	path := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/containers/abc/json") {
			_, _ = w.Write([]byte(`{"Id":"abc","Name":"/demo","Created":"today","Config":{"Image":"demo","Env":["SECRET=hidden"]},"State":{"Status":"running","ExitCode":0}}`))
			return
		}
		http.NotFound(w, r)
	})}
	go srv.Serve(l)
	t.Cleanup(func() { _ = srv.Close(); _ = l.Close() })
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "must-not-run")}, Endpoint: Endpoint{Host: "unix://" + path}}
	text, err := d.Detail(context.Background(), Resource{Kind: Containers, Target: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "ID: abc") || strings.Contains(text, "SECRET") {
		t.Fatalf("unexpected detail: %s", text)
	}
}
