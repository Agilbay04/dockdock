package docker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKStatsSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		if strings.HasSuffix(r.URL.Path, "/version") {
			fmt.Fprint(w, `{"Os":"linux"}`)
			return
		}
		if r.URL.Path != "/v1.45/containers/id/stats" || r.URL.Query().Get("stream") != "false" || r.URL.Query().Has("one-shot") {
			t.Errorf("unexpected request %s", r.URL)
		}
		fmt.Fprint(w, `{"cpu_stats":{"cpu_usage":{"total_usage":300},"system_cpu_usage":1000,"online_cpus":2},"precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":600},"memory_stats":{"usage":1024,"limit":4096,"stats":{"inactive_file":512}},"networks":{"eth0":{"rx_bytes":100,"tx_bytes":200}},"blkio_stats":{"io_service_bytes_recursive":[{"op":"Read","value":300},{"op":"Write","value":400}]},"pids_stats":{"current":3},"secret":"hidden"}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, err := a.stats(context.Background(), Resource{Kind: Containers, Target: "id"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CPUPerc: 100.00%", "MemUsage: 512B / 4KiB", "MemPerc: 12.50%", "NetIO:", "BlockIO:", "PIDs: 3"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s: %s", want, got)
		}
	}
	if strings.Contains(got, "hidden") {
		t.Fatal(got)
	}
}
