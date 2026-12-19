package docker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func statsFixture(t *testing.T, body, daemonOS string) (string, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_ping":
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
		case strings.HasSuffix(r.URL.Path, "/version"):
			fmt.Fprintf(w, `{"Os":%q}`, daemonOS)
		case strings.HasSuffix(r.URL.Path, "/containers/id/stats"):
			fmt.Fprint(w, body)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	return a.stats(context.Background(), Resource{Kind: Containers, Target: "id"})
}

func TestSDKStatsPresence(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wants      []string
		invalid    bool
	}{
		{name: "empty", body: `{}`, invalid: true},
		{name: "null", body: `null`, invalid: true},
		{name: "only_pids", body: `{"os_type":"linux","pids_stats":{"current":3}}`, wants: []string{"CPUPerc: —", "MemUsage: — / —", "MemPerc: —", "NetIO: —", "BlockIO: —", "PIDs: 3"}},
		{name: "empty_groups", body: `{"os_type":"linux","cpu_stats":{},"precpu_stats":{},"memory_stats":{},"networks":null,"blkio_stats":{},"pids_stats":{}}`, wants: []string{"CPUPerc: —", "MemUsage: — / —", "MemPerc: —", "NetIO: —", "BlockIO: —", "PIDs: —"}},
		{name: "partial_groups", body: `{"os_type":"linux","cpu_stats":{"cpu_usage":{"total_usage":5}},"memory_stats":{"usage":1024},"networks":{"eth0":{"rx_bytes":0}},"blkio_stats":{"io_service_bytes_recursive":[{"op":"Read"}]},"pids_stats":{"limit":0}}`, wants: []string{"CPUPerc: —", "MemUsage: 1KiB / —", "MemPerc: —", "NetIO: —", "BlockIO: —", "PIDs: —"}},
		{name: "explicit_zeros", body: `{"os_type":"linux","cpu_stats":{"cpu_usage":{"total_usage":0},"system_cpu_usage":2,"online_cpus":1},"precpu_stats":{"cpu_usage":{"total_usage":0},"system_cpu_usage":1},"memory_stats":{"usage":0,"limit":4096},"networks":{},"blkio_stats":{"io_service_bytes_recursive":[]},"pids_stats":{"current":0}}`, wants: []string{"CPUPerc: 0.00%", "MemUsage: 0B / 4KiB", "MemPerc: 0.00%", "NetIO: 0B / 0B", "BlockIO: 0B / 0B", "PIDs: 0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := statsFixture(t, tc.body, "linux")
			if tc.invalid {
				if err == nil || got != "" {
					t.Fatalf("invalid snapshot accepted: %q, %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in %s", want, got)
				}
			}
		})
	}
}

func TestSDKStatsWindowsPresenceAndIntervals(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wants      []string
	}{
		{"reported_zero", `{"os_type":"windows","read":"2026-01-01T00:00:02Z","preread":"2026-01-01T00:00:01Z","num_procs":4,"cpu_stats":{"cpu_usage":{"total_usage":0}},"precpu_stats":{"cpu_usage":{"total_usage":0}},"memory_stats":{"privateworkingset":0},"storage_stats":{"read_size_bytes":0,"write_size_bytes":0}}`, []string{"CPUPerc: 0.00%", "MemUsage: 0B / —", "MemPerc: —", "BlockIO: 0B / 0B", "NetIO: —", "PIDs: —"}},
		{"missing_groups", `{"os_type":"windows","memory_stats":{},"storage_stats":{"read_size_bytes":0}}`, []string{"CPUPerc: —", "MemUsage: — / —", "MemPerc: —", "BlockIO: —", "PIDs: —"}},
		{"zero_interval", `{"os_type":"windows","read":"2026-01-01T00:00:01Z","preread":"2026-01-01T00:00:01Z","num_procs":4,"cpu_stats":{"cpu_usage":{"total_usage":10}},"precpu_stats":{"cpu_usage":{"total_usage":5}}}`, []string{"CPUPerc: —"}},
		{"reverse_interval", `{"os_type":"windows","read":"2026-01-01T00:00:01Z","preread":"2026-01-01T00:00:02Z","num_procs":4,"cpu_stats":{"cpu_usage":{"total_usage":10}},"precpu_stats":{"cpu_usage":{"total_usage":5}}}`, []string{"CPUPerc: —"}},
		{"counter_reset", `{"os_type":"windows","read":"2026-01-01T00:00:02Z","preread":"2026-01-01T00:00:01Z","num_procs":4,"cpu_stats":{"cpu_usage":{"total_usage":5}},"precpu_stats":{"cpu_usage":{"total_usage":10}}}`, []string{"CPUPerc: —"}},
		{"missing_previous", `{"os_type":"windows","read":"2026-01-01T00:00:02Z","num_procs":4,"cpu_stats":{"cpu_usage":{"total_usage":10}}}`, []string{"CPUPerc: —"}},
		{"missing_processors", `{"os_type":"windows","read":"2026-01-01T00:00:02Z","preread":"2026-01-01T00:00:01Z","cpu_stats":{"cpu_usage":{"total_usage":10}},"precpu_stats":{"cpu_usage":{"total_usage":5}}}`, []string{"CPUPerc: —"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := statsFixture(t, tc.body, "windows")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in %s", want, got)
				}
			}
		})
	}
}

func TestSDKStatsLinuxLegacyCPUsAndCache(t *testing.T) {
	got, err := statsFixture(t, `{"os_type":"linux","cpu_stats":{"cpu_usage":{"total_usage":300,"percpu_usage":[100,200]},"system_cpu_usage":1000},"precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":600},"memory_stats":{"usage":1024,"limit":4096,"stats":{"total_inactive_file":256,"inactive_file":512}}}`, "windows")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CPUPerc: 100.00%", "MemUsage: 768B / 4KiB", "MemPerc: 18.75%"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func TestSDKStatsInvalidResponseDoesNotExposeValues(t *testing.T) {
	for _, body := range []string{`{"memory_stats":{"usage":"private-fixture"}}`, `{"pids_stats":{"current":1}} {"secret":"private-fixture"}`, `{"os_type":"private-fixture","pids_stats":null}`} {
		got, err := statsFixture(t, body, "")
		if strings.Contains(got, "private-fixture") || (err != nil && strings.Contains(err.Error(), "private-fixture")) {
			t.Fatalf("response value leaked: %q, %v", got, err)
		}
		if strings.Contains(body, `"usage"`) && err == nil {
			t.Fatal("invalid metric accepted")
		}
		if strings.Contains(body, `} {`) && err == nil {
			t.Fatal("multiple snapshots accepted")
		}
	}
}

func TestSDKStatsCancellationDuringBodyAndOSFallback(t *testing.T) {
	for _, mode := range []string{"body", "fallback"} {
		t.Run(mode, func(t *testing.T) {
			started := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", "1.45")
					fmt.Fprint(w, "OK")
					return
				}
				if strings.HasSuffix(r.URL.Path, "/stats") && mode == "fallback" {
					fmt.Fprint(w, `{"memory_stats":{"usage":1024}}`)
					return
				}
				if mode == "body" {
					fmt.Fprint(w, `{"cpu_stats":`)
					w.(http.Flusher).Flush()
				}
				close(started)
				<-r.Context().Done()
			}))
			defer srv.Close()
			a, err := newSDKAdapter(srv.URL, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := a.stats(ctx, Resource{Kind: Containers, Target: "id"}); done <- err }()
			select {
			case <-started:
				cancel()
			case <-time.After(5 * time.Second):
				t.Fatal("request did not reach boundary")
			}
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("wrong cancellation error: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("stats did not cancel")
			}
		})
	}
}

func TestSDKStatsFailedOSFallbackRetainsPortableMetrics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		if strings.HasSuffix(r.URL.Path, "/version") {
			http.Error(w, "private-fixture", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, `{"memory_stats":{"usage":1024,"limit":4096},"networks":{"eth0":{"rx_bytes":100,"tx_bytes":200}},"pids_stats":{"current":3}}`)
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, err := a.stats(context.Background(), Resource{Kind: Containers, Target: "id"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CPUPerc: —", "MemUsage: — / —", "NetIO: 100B / 200B", "PIDs: 3"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "private-fixture") {
		t.Fatal("lookup error leaked")
	}
}

func TestSDKStatsOldResponseUsesDaemonOS(t *testing.T) {
	for _, tc := range []struct{ os, body, want string }{
		{"windows", `{"memory_stats":{"privateworkingset":2048},"storage_stats":{"read_size_bytes":0,"write_size_bytes":0}}`, "MemUsage: 2KiB / —"},
		{"linux", `{"memory_stats":{"usage":1024,"limit":4096}}`, "MemUsage: 1KiB / 4KiB"},
		{"", `{"memory_stats":{"usage":1024,"limit":4096,"privateworkingset":2048}}`, "MemUsage: —"},
	} {
		t.Run(tc.os, func(t *testing.T) {
			got, err := statsFixture(t, tc.body, tc.os)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("missing %q in %s", tc.want, got)
			}
		})
	}
}

func TestSDKStatsWindowsSnapshot(t *testing.T) {
	got, err := statsFixture(t, `{"os_type":"windows","read":"2026-01-01T00:00:02Z","preread":"2026-01-01T00:00:01Z","num_procs":4,"cpu_stats":{"cpu_usage":{"total_usage":11000000}},"precpu_stats":{"cpu_usage":{"total_usage":1000000}},"memory_stats":{"privateworkingset":2048},"storage_stats":{"read_size_bytes":300,"write_size_bytes":400},"networks":{"eth0":{"rx_bytes":100,"tx_bytes":200}}}`, "linux")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CPUPerc: 25.00%", "MemUsage: 2KiB / —", "MemPerc: —", "NetIO: 100B / 200B", "BlockIO: 300B / 400B", "PIDs: —"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}
