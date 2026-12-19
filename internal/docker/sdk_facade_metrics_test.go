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

func TestSDKFacadeMetricsAndLogsUseSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket")
	}
	path := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_ping":
			w.Header().Set("API-Version", "1.52")
			fmt.Fprint(w, "OK")
		case strings.HasSuffix(r.URL.Path, "/containers/id/json"):
			fmt.Fprint(w, `{"Config":{"Tty":true}}`)
		case strings.HasSuffix(r.URL.Path, "/containers/id/logs"):
			fmt.Fprint(w, "hello\n")
		case strings.HasSuffix(r.URL.Path, "/containers/id/stats"):
			fmt.Fprint(w, `{"pids_stats":{"current":3}}`)
		case strings.HasSuffix(r.URL.Path, "/system/df"):
			fmt.Fprint(w, `{"ImageUsage":{"TotalCount":4,"ActiveCount":2,"TotalSize":3400,"Reclaimable":1000}}`)
		default:
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { _ = srv.Close(); _ = l.Close() })
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "must-not-run")}, Endpoint: Endpoint{Host: "unix://" + path}}
	r := Resource{Kind: Containers, Target: "id"}
	for _, tc := range []struct {
		name string
		call func() (string, error)
		want string
	}{
		{"logs", func() (string, error) { return d.Logs(context.Background(), r) }, "hello"},
		{"stats", func() (string, error) { return d.Stats(context.Background(), r) }, "PIDs: 3"},
		{"disk", func() (string, error) { return d.Detail(context.Background(), Resource{Kind: DiskUsageSection}) }, "Total: 4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.call()
			if err != nil || !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
