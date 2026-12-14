package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

const hostMetricsFixture = "cpu  10 20 30 40 50 60 70 80 9 8\ncpu0 1 2 3 4\nintr 10\nMemTotal: 1000 kB\nMemFree: 10 kB\nMemAvailable: 400 kB\n"

type hostMetricsRunner func(context.Context, ...string) ([]byte, error)

func (f hostMetricsRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	return f(ctx, args...)
}

func TestHostMetricsRejectsInvalidProcData(t *testing.T) {
	for name, data := range map[string]string{
		"empty":                   "",
		"partial CPU":             strings.Replace(hostMetricsFixture, "10 20 30 40 50 60 70 80 9 8", "10 20 30 40", 1),
		"missing CPU":             strings.Replace(hostMetricsFixture, "cpu  ", "cpu9 ", 1),
		"duplicate CPU":           hostMetricsFixture + "cpu 1 2 3 4 5\n",
		"negative CPU":            strings.Replace(hostMetricsFixture, "10 20", "-10 20", 1),
		"signed CPU":              strings.Replace(hostMetricsFixture, "10 20", "+10 20", 1),
		"CPU overflow":            strings.Replace(hostMetricsFixture, "10 20", "18446744073709551615 20", 1),
		"CPU token overflow":      strings.Replace(hostMetricsFixture, "10 20", "18446744073709551616 20", 1),
		"zero CPU":                "cpu 0 0 0 0 0\nMemTotal: 1 kB\nMemAvailable: 0 kB\n",
		"guest impossible":        strings.Replace(hostMetricsFixture, "80 9 8", "80 11 8", 1),
		"guest nice impossible":   strings.Replace(hostMetricsFixture, "80 9 8", "80 9 21", 1),
		"unknown CPU fields":      strings.Replace(hostMetricsFixture, "80 9 8", "80 9 8 1", 1),
		"missing total":           strings.Replace(hostMetricsFixture, "MemTotal:", "MemOther:", 1),
		"missing available":       strings.Replace(hostMetricsFixture, "MemAvailable:", "MemOther:", 1),
		"duplicate total":         hostMetricsFixture + "MemTotal: 1 kB\n",
		"duplicate available":     hostMetricsFixture + "MemAvailable: 1 kB\n",
		"partial memory":          strings.Replace(hostMetricsFixture, "MemTotal: 1000 kB", "MemTotal:", 1),
		"wrong unit":              strings.Replace(hostMetricsFixture, "1000 kB", "1000 MB", 1),
		"missing unit":            strings.Replace(hostMetricsFixture, "1000 kB", "1000", 1),
		"extra memory token":      strings.Replace(hostMetricsFixture, "1000 kB", "1000 kB extra", 1),
		"zero total":              strings.Replace(hostMetricsFixture, "1000 kB", "0 kB", 1),
		"available exceeds total": strings.Replace(hostMetricsFixture, "400 kB", "1001 kB", 1),
		"byte overflow":           strings.Replace(hostMetricsFixture, "1000 kB", "18014398509481984 kB", 1),
		"available overflow":      strings.Replace(hostMetricsFixture, "400 kB", "18014398509481984 kB", 1),
		"negative memory":         strings.Replace(hostMetricsFixture, "1000 kB", "-1 kB", 1),
		"partial line":            strings.TrimSuffix(hostMetricsFixture, "\n"),
		"oversized":               hostMetricsFixture + strings.Repeat("x", hostMetricsLimit),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := parseHostMetrics([]byte(data))
			if err == nil || got != (HostMetrics{}) {
				t.Fatalf("accepted invalid data: %+v %v", got, err)
			}
			if err.Error() != "host metrics unavailable" {
				t.Fatalf("unsafe error %q", err)
			}
		})
	}
}
func TestHostMetricsCancellation(t *testing.T) {
	for _, stage := range []string{"before", "verify", "remote", "remote success after cancel"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := &connectionRunner{contexts: map[string]string{"metrics": "ssh://metrics-alias"}}
			_, ep, err := inspectConnection(ctx, r, "metrics")
			if err != nil {
				t.Fatal(err)
			}
			d := Docker{Endpoint: ep}
			probes := 0
			d.Exec = hostMetricsRunner(func(c context.Context, args ...string) ([]byte, error) {
				probes++
				if stage == "verify" {
					cancel()
					return nil, fmt.Errorf("private host response")
				}
				return r.Run(c, args...)
			})
			d.remoteExec = hostMetricsRunner(func(c context.Context, args ...string) ([]byte, error) {
				probes++
				cancel()
				if stage == "remote success after cancel" {
					return []byte(hostMetricsFixture), nil
				}
				return nil, c.Err()
			})
			if stage == "before" {
				cancel()
			}
			got, err := d.HostMetrics(ctx)
			if !errors.Is(err, context.Canceled) || got != (HostMetrics{}) {
				t.Fatalf("got %+v %v", got, err)
			}
			if stage == "before" && probes != 0 {
				t.Fatalf("cancelled request probed %d times", probes)
			}
		})
	}
}

func TestHostMetricsUnsupportedDoesNotProbe(t *testing.T) {
	for _, host := range []string{"", "tcp://remote:2375", "npipe:////./pipe/docker_engine", "https://remote", "unix://remote/var/run/docker.sock", "unix:relative", "unix:///run/docker.sock?x=1", "ssh://metrics-alias", "ssh://-unsafe", "ssh://ops:secret@host", "ssh://host:99999", "ssh://host/other"} {
		t.Run(host, func(t *testing.T) {
			probe := hostMetricsRunner(func(context.Context, ...string) ([]byte, error) {
				t.Fatal("unsupported endpoint probed")
				return nil, nil
			})
			d := Docker{Exec: probe, Endpoint: Endpoint{Host: host}, remoteExec: probe}
			got, err := d.HostMetrics(context.Background())
			if !errors.Is(err, ErrHostMetricsUnsupported) || got != (HostMetrics{}) {
				t.Fatalf("got %+v %v", got, err)
			}
		})
	}
	for _, goos := range []string{"darwin", "windows", "freebsd"} {
		d := Docker{Endpoint: Endpoint{Host: "unix:///run/docker.sock"}}
		_, err := d.hostMetrics(context.Background(), goos, func(context.Context) ([]byte, error) { t.Fatal("non-Linux local probe"); return nil, nil })
		if !errors.Is(err, ErrHostMetricsUnsupported) {
			t.Fatalf("%s: %v", goos, err)
		}
	}
}

func TestHostMetricsLocalLinuxValidatesBeforeReading(t *testing.T) {
	for _, named := range []bool{false, true} {
		for _, changed := range []bool{false, true} {
			if !named && changed {
				continue
			}
			t.Run(fmt.Sprintf("named=%t/changed=%t", named, changed), func(t *testing.T) {
				d := Docker{Endpoint: Endpoint{Host: "unix:///run/docker.sock"}}
				var r *connectionRunner
				if named {
					r = &connectionRunner{contexts: map[string]string{"local": "unix:///run/docker.sock"}}
					_, ep, err := inspectConnection(context.Background(), r, "local")
					if err != nil {
						t.Fatal(err)
					}
					d.Endpoint = ep
					d.Exec = r
					if changed {
						r.contexts["local"] = "ssh://changed-alias"
					}
				}
				reads := 0
				got, err := d.hostMetrics(context.Background(), "linux", func(ctx context.Context) ([]byte, error) {
					reads++
					if _, ok := ctx.Deadline(); !ok {
						t.Fatal("unbounded local read")
					}
					return []byte(hostMetricsFixture), nil
				})
				if changed {
					if err == nil || reads != 0 || got != (HostMetrics{}) {
						t.Fatalf("changed context sampled: %+v %v reads=%d", got, err, reads)
					}
				} else if err != nil || got.CPUTotal != 360 || reads != 1 {
					t.Fatalf("sample %+v %v reads=%d", got, err, reads)
				}
			})
		}
	}
}

func TestHostMetricsBoundedProcRead(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		t.Run(fmt.Sprint(oversized), func(t *testing.T) {
			var paths []string
			out, err := readHostMetricsFiles(context.Background(), func(path string) (io.ReadCloser, error) {
				paths = append(paths, path)
				if path == "/proc/stat" {
					return io.NopCloser(strings.NewReader("cpu 10 20 30 40 50\n")), nil
				}
				data := "MemTotal: 1000 kB\nMemAvailable: 400 kB\n"
				if oversized {
					data += strings.Repeat("x", hostMetricsLimit)
				}
				return io.NopCloser(strings.NewReader(data)), nil
			})
			if !reflect.DeepEqual(paths, []string{"/proc/stat", "/proc/meminfo"}) {
				t.Fatalf("paths %v", paths)
			}
			if oversized {
				if err == nil || out != nil {
					t.Fatalf("oversize returned %d bytes: %v", len(out), err)
				}
			} else {
				got, e := parseHostMetrics(out)
				if err != nil || e != nil || got.CPUTotal != 150 || got.MemoryTotal != 1024000 {
					t.Fatalf("read %v parse %+v %v", err, got, e)
				}
			}
		})
	}
}

func TestHostMetricsProcOpenCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := readHostMetricsFiles(ctx, func(string) (io.ReadCloser, error) {
			close(started)
			<-release
			close(finished)
			return nil, fmt.Errorf("private filesystem path")
		})
		result <- err
	}()
	<-started
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%v", err)
		}
	case <-time.After(time.Second):
		t.Error("open blocked caller cancellation")
	}
	close(release)
	<-finished
}

func TestHostMetricsPreservesBoundaryCancellation(t *testing.T) {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		for _, stage := range []string{"verify", "local read"} {
			t.Run(stage+cause.Error(), func(t *testing.T) {
				r := &connectionRunner{contexts: map[string]string{"local": "unix:///run/docker.sock"}}
				_, ep, err := inspectConnection(context.Background(), r, "local")
				if err != nil {
					t.Fatal(err)
				}
				d := Docker{Endpoint: ep, Exec: r}
				if stage == "verify" {
					d.Exec = hostMetricsRunner(func(context.Context, ...string) ([]byte, error) { return nil, fmt.Errorf("private data: %w", cause) })
				}
				_, err = d.hostMetrics(context.Background(), "linux", func(context.Context) ([]byte, error) { return nil, fmt.Errorf("private data: %w", cause) })
				if !errors.Is(err, cause) || err.Error() != cause.Error() {
					t.Fatalf("cancellation lost or leaked: %v", err)
				}
			})
		}
	}
}

func TestHostMetricsSSHFailuresNeverFallBack(t *testing.T) {
	for _, mode := range []string{"changed context", "authentication", "oversized", "partial", "verify failure"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			r := &connectionRunner{contexts: map[string]string{"metrics": "ssh://ops@metrics-alias:2222"}}
			_, ep, err := inspectConnection(ctx, r, "metrics")
			if err != nil {
				t.Fatal(err)
			}
			ep.executionAddress = ep.address
			calls := 0
			d := Docker{Exec: r, Endpoint: ep, remoteExec: hostMetricsRunner(func(context.Context, ...string) ([]byte, error) {
				calls++
				switch mode {
				case "oversized":
					return []byte(hostMetricsFixture + strings.Repeat("x", hostMetricsLimit)), nil
				case "partial":
					return []byte("cpu 1 2 3 4 5\n"), nil
				default:
					return nil, fmt.Errorf("private host authentication response")
				}
			})}
			if mode == "changed context" {
				r.contexts["metrics"] = "ssh://changed-alias"
			}
			if mode == "verify failure" {
				d.Exec = hostMetricsRunner(func(context.Context, ...string) ([]byte, error) {
					return nil, fmt.Errorf("private host inspect response")
				})
			}
			got, err := d.hostMetrics(ctx, "linux", func(context.Context) ([]byte, error) {
				t.Fatal("remote failure sampled local machine")
				return nil, nil
			})
			if err == nil || err.Error() != "host metrics unavailable" || got != (HostMetrics{}) {
				t.Fatalf("%+v %v", got, err)
			}
			wantCalls := 1
			if mode == "changed context" || mode == "verify failure" {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatalf("SSH calls=%d want=%d", calls, wantCalls)
			}
		})
	}
}

func TestHostMetricsSSHAddressForms(t *testing.T) {
	for _, row := range []struct{ address, target, port string }{
		{"ssh://metrics-alias", "metrics-alias", ""},
		{"ssh://ops@192.0.2.5:2222", "ops@192.0.2.5", "2222"},
		{"ssh://ops@[2001:db8::5]:2222", "ops@[2001:db8::5]", "2222"},
	} {
		t.Run(row.address, func(t *testing.T) {
			r := &connectionRunner{contexts: map[string]string{"metrics": row.address}}
			_, ep, err := inspectConnection(context.Background(), r, "metrics")
			if err != nil {
				t.Fatal(err)
			}
			d := Docker{Exec: r, Endpoint: ep, remoteExec: hostMetricsRunner(func(_ context.Context, args ...string) ([]byte, error) {
				want := []string{"-o", "ConnectTimeout=3", "-o", "ConnectionAttempts=1", "-o", "BatchMode=yes", "-T"}
				if row.port != "" {
					want = append(want, "-p", row.port)
				}
				want = append(want, "--", row.target, quoteRemote("cat", "--", "/proc/stat", "/proc/meminfo"))
				if !reflect.DeepEqual(args, want) {
					t.Fatalf("argv %q want %q", args, want)
				}
				return []byte(hostMetricsFixture), nil
			})}
			// SSH sampling is allowed even from a non-Linux client, but never locally.
			_, err = d.hostMetrics(context.Background(), "darwin", func(context.Context) ([]byte, error) { t.Fatal("local probe"); return nil, nil })
			if err != nil {
				t.Fatal(err)
			}
			if len(r.calls) != 2 {
				t.Fatalf("context not revalidated: %v", r.calls)
			}
		})
	}
}

func TestHostMetricsProcCancellationAfterOpenDoesNotRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &hostMetricsReadGuard{closed: make(chan struct{})}
	_, err := readHostMetricsFiles(ctx, func(string) (io.ReadCloser, error) { cancel(); return reader, nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	// The worker may finish after the cancelled caller has returned.
	select {
	case <-reader.closed:
		if reader.read {
			t.Fatal("read started after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("opened file was not closed")
	}
}

type hostMetricsReadGuard struct {
	read   bool
	closed chan struct{}
}

func (r *hostMetricsReadGuard) Read([]byte) (int, error) { r.read = true; return 0, io.EOF }
func (r *hostMetricsReadGuard) Close() error             { close(r.closed); return nil }

func TestHostMetricsSSHUsesPinnedEndpoint(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"metrics": "ssh://ops@metrics-alias:2222"}}
	_, ep, err := inspectConnection(ctx, r, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	d := Docker{Exec: r, Endpoint: ep, remoteExec: hostMetricsRunner(func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		want := []string{"-o", "ConnectTimeout=3", "-o", "ConnectionAttempts=1", "-o", "BatchMode=yes", "-T", "-p", "2222", "--", "ops@metrics-alias", "'cat' '--' '/proc/stat' '/proc/meminfo'"}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("argv = %#v", args)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 3*time.Second {
			t.Fatal("missing bounded deadline")
		}
		return []byte(hostMetricsFixture), nil
	})}
	got, err := d.HostMetrics(ctx)
	want := HostMetrics{CPUTotal: 360, CPUIdle: 90, MemoryTotal: 1024000, MemoryAvailable: 409600}
	if err != nil || got != want || calls != 1 {
		t.Fatalf("metrics=%+v err=%v calls=%d", got, err, calls)
	}
}
