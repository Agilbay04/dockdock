package docker

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSDKFacadeEnrichmentUsesSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket")
	}
	path := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	image := "sha256:" + strings.Repeat("a", 64)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_ping":
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
		case strings.HasSuffix(r.URL.Path, "/containers/abc/json"):
			fmt.Fprintf(w, `{"Id":"abc","Name":"/demo","Image":%q,"Config":{"ExposedPorts":{"80/tcp":{}},"Env":["SECRET=hidden"]},"State":{"Status":"running","Health":{"Status":"healthy"}},"NetworkSettings":{"Ports":{"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"}]}}}`, image)
		default:
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { _ = srv.Close(); _ = l.Close() })
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "must-not-run")}, Endpoint: Endpoint{Host: "unix://" + path}}
	meta, err := d.containerMetadata(context.Background(), []Resource{{ID: "abc"}})
	if err != nil {
		t.Fatal(err)
	}
	c := meta["abc"]
	ports, err := metadataPorts(c)
	if err != nil || c.ImageID != image || c.Health != "healthy" || len(ports) != 1 || ports[0].HostPort != "8080" {
		t.Fatalf("metadata %+v ports %+v error %v", c, ports, err)
	}
}
