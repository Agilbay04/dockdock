package docker

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestReadPhaseMeasurementsAndCacheCounters(t *testing.T) {
	perf := &performance{}
	d := Docker{Exec: &metadataRunner{}, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{perf: perf}}
	ctx := context.Background()
	base, _ := d.ListBase(ctx, Containers)
	_, _ = d.EnrichList(ctx, Containers, base)
	images, _ := d.ListBase(ctx, Images)
	_, _ = d.EnrichList(ctx, Images, images)
	got := perf.snapshot()
	if got.Phases[phaseBaseList].Calls != 2 || got.Phases[phaseEnrichment].Calls != 2 || got.Phases[phaseSnapshot].Calls != 1 || got.CacheHits != 1 || got.CacheMisses != 1 {
		t.Fatalf("phase/counter measurements: %+v", got)
	}
	for _, phase := range []perfPhase{phaseBaseList, phaseEnrichment, phaseSnapshot} {
		if got.Phases[phase].Nanoseconds == 0 {
			t.Fatal("phase timer absent", phase)
		}
	}
}

func BenchmarkReadListCycle(b *testing.B) {
	for _, progressive := range []bool{false, true} {
		name := "synchronous"
		if progressive {
			name = "progressive-shared"
		}
		b.Run(name, func(b *testing.B) {
			runner := &metadataRunner{}
			perf := &performance{}
			d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{perf: perf}}
			ctx := context.Background()
			total := 0
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				d.InvalidateReadCache()
				for _, section := range []Section{Containers, Images} {
					if progressive {
						rows, err := d.ListBase(ctx, section)
						if err != nil {
							b.Fatal(err)
						}
						if _, err = d.EnrichList(ctx, section, rows); err != nil {
							b.Fatal(err)
						}
					} else {
						if _, err := d.List(ctx, section); err != nil {
							b.Fatal(err)
						}
					}
				}
				total += len(runner.calls)
				runner.calls = runner.calls[:0]
			}
			b.StopTimer()
			b.ReportMetric(float64(total)/float64(b.N), "CLI-requests/op")
			if progressive {
				got := perf.snapshot()
				b.ReportMetric(float64(got.Phases[phaseSnapshot].Calls)/float64(b.N), "snapshots/op")
			}
		})
	}
}

func TestProcessPerformanceIsOptInMemoryOnly(t *testing.T) {
	perf := &performance{}
	p := Process{Path: os.Args[0], Env: append(os.Environ(), "DOCKDOCK_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0"), Timeout: 5 * time.Second, perf: perf}
	_, err := p.Run(context.Background(), "-test.run=TestProcessBoundary", "--", "neutral-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	p.Path = "/example.test/missing"
	_, err = p.Run(context.Background(), "never-record-this")
	if err == nil {
		t.Fatal("expected process error")
	}
	got := perf.snapshot()
	if got.Phases[phaseProcess].Calls != 2 || got.Phases[phaseProcess].Errors != 1 || got.Phases[phaseProcess].Nanoseconds <= 0 {
		t.Fatalf("process measurements: %+v", got)
	}
}
