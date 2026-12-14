package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type snapshotRunner struct {
	mu           sync.Mutex
	base         metadataRunner
	started      chan struct{}
	release      chan struct{}
	once         sync.Once
	inspectCalls int
}

func (r *snapshotRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if strings.Contains(strings.Join(args, " "), "container inspect") {
		r.mu.Lock()
		r.inspectCalls++
		r.mu.Unlock()
		r.once.Do(func() { close(r.started) })
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.base.Run(ctx, args...)
}
func TestOpenDockerInitializesSessionReadState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable fixture")
	}
	isolateUserConfig(t)
	dir := t.TempDir()
	script := `#!/bin/sh
printf '%s' '[{"Name":"demo","Endpoints":{"docker":{"Host":"unix:///example.test"}}}]'
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	d, err := OpenDocker(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if d.reads == nil {
		t.Fatal("OpenDocker has no session read state")
	}
	copy := d
	if copy.reads != d.reads {
		t.Fatal("session copies do not share read state")
	}
}

func TestConnectCreatesNewReadStateAndInvalidatesOld(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"demo": "ssh://demo.example.test"}}
	c, ep, err := inspectConnection(ctx, r, "demo")
	if err != nil {
		t.Fatal(err)
	}
	old := &readState{endpoint: ep, meta: map[string]containerMetadata{"old": {ID: "old"}}, completed: time.Now()}
	d := Docker{Exec: r, Endpoint: ep, reads: old}
	next, err := d.Connect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if next.reads == nil || next.reads == old {
		t.Fatal("Connect did not create isolated read state")
	}
	old.mu.Lock()
	retained := old.meta != nil
	old.mu.Unlock()
	if retained {
		t.Fatal("previous endpoint snapshot retained")
	}
}

func TestInvalidateReadCacheDiscardsCompletedSnapshot(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	base, _ := d.ListBase(context.Background(), Containers)
	_, _ = d.EnrichList(context.Background(), Containers, base)
	d.InvalidateReadCache()
	runner.fail = true
	got, err := d.EnrichList(context.Background(), Containers, base)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].PortsKnown || got[0].MetadataError == "" {
		t.Fatal("invalidation reused old snapshot", got)
	}
	// Invalidation also discards complete-list provenance: relist + inspect.
	if len(runner.calls) != 4 {
		t.Fatal("no recollection", len(runner.calls))
	}
	runner.fail = false
	got, _ = d.EnrichList(context.Background(), Containers, base)
	if !got[0].PortsKnown || len(runner.calls) != 5 {
		t.Fatal("failure was cached", got, len(runner.calls))
	}
}

func TestInvalidateReadCacheStopsInflightPublication(t *testing.T) {
	runner := &snapshotRunner{started: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-runner.release:
		default:
			close(runner.release)
		}
	}()
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	base, _ := d.ListBase(context.Background(), Containers)
	first := make(chan []Resource, 1)
	go func() { got, _ := d.EnrichList(context.Background(), Containers, base); first <- got }()
	<-runner.started
	d.InvalidateReadCache()
	select {
	case got := <-first:
		if got[0].PortsKnown {
			t.Fatal("invalidated flight stayed known", got)
		}
	case <-time.After(time.Second):
		t.Fatal("invalidated flight not cancelled")
	}
	runner.mu.Lock()
	runner.base.fail = true
	runner.mu.Unlock()
	close(runner.release)
	got, _ := d.EnrichList(context.Background(), Containers, base)
	if got[0].PortsKnown {
		t.Fatal("invalidated flight republished", got)
	}
}

func TestConcurrentEnrichmentDeduplicatesOneCollector(t *testing.T) {
	runner := &snapshotRunner{started: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-runner.release:
		default:
			close(runner.release)
		}
	}()
	perf := &performance{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{perf: perf}}
	base, _ := d.ListBase(context.Background(), Containers)
	const consumers = 24
	results := make(chan []Resource, consumers)
	for range consumers {
		go func() { got, _ := d.EnrichList(context.Background(), Containers, base); results <- got }()
	}
	<-runner.started
	deadline := time.Now().Add(time.Second)
	for perf.snapshot().SharedWaits != consumers-1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if perf.snapshot().SharedWaits != consumers-1 {
		t.Fatal("consumers did not join one flight", perf.snapshot())
	}
	close(runner.release)
	for range consumers {
		select {
		case got := <-results:
			if len(got) != 2 || !got[0].PortsKnown {
				t.Fatal(got)
			}
		case <-time.After(time.Second):
			t.Fatal("consumer blocked")
		}
	}
	runner.mu.Lock()
	calls := runner.inspectCalls
	runner.mu.Unlock()
	if calls != 1 {
		t.Fatal("fanout", calls)
	}
}

func TestEndpointSwitchCannotResurrectPreviousSnapshot(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///first.example.test"}, reads: &readState{}}
	base, _ := d.ListBase(context.Background(), Containers)
	_, _ = d.EnrichList(context.Background(), Containers, base)
	runner.fail = true
	d.Endpoint.Host = "unix:///second.example.test"
	_, _ = d.EnrichList(context.Background(), Containers, base)
	d.Endpoint.Host = "unix:///first.example.test"
	got, _ := d.EnrichList(context.Background(), Containers, base)
	if got[0].PortsKnown {
		t.Fatal("previous endpoint cache resurrected after failed switch")
	}
	if len(runner.calls) != 6 {
		t.Fatal("endpoint collection bypassed", len(runner.calls))
	}
}

func TestReadSnapshotFreshnessExpires(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	base, _ := d.ListBase(context.Background(), Containers)
	_, _ = d.EnrichList(context.Background(), Containers, base)
	d.reads.mu.Lock()
	d.reads.completed = time.Now().Add(-readSnapshotTTL - time.Second)
	d.reads.mu.Unlock()
	runner.fail = true
	got, _ := d.EnrichList(context.Background(), Containers, base)
	if got[0].PortsKnown || got[0].MetadataError == "" || len(runner.calls) != 3 {
		t.Fatal("expired metadata reused", got, len(runner.calls))
	}
}

func TestImagesFirstSnapshotIsReusedByContainers(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	images, _ := d.ListBase(context.Background(), Images)
	images, _ = d.EnrichList(context.Background(), Images, images)
	base, _ := d.ListBase(context.Background(), Containers)
	containers, _ := d.EnrichList(context.Background(), Containers, base)
	if len(runner.calls) != 4 || !images[0].Usage.Known || !containers[0].PortsKnown {
		t.Fatal("images-first snapshot not shared", len(runner.calls), images, containers)
	}
}

func TestSnapshotPartialCollectionNeverEstablishesUnused(t *testing.T) {
	for _, mode := range []string{"failed", "partial"} {
		t.Run(mode, func(t *testing.T) {
			runner := &metadataRunner{fail: mode == "failed", partial: mode == "partial"}
			d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
			images, _ := d.ListBase(context.Background(), Images)
			got, err := d.EnrichList(context.Background(), Images, images)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range got {
				if row.Usage.Known || row.MetadataError == "" || UsageText(row) == "Unused" {
					t.Fatal("incomplete usage promoted", row)
				}
			}
			d.reads.mu.Lock()
			cached := d.reads.meta != nil
			d.reads.mu.Unlock()
			if cached {
				t.Fatal("partial snapshot cached")
			}
		})
	}
}

func TestInvalidationRejectsLateBaseCompletenessProof(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	runner := &metadataRunner{}
	calls := 0
	d := Docker{Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}, Exec: runnerFunc(func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			close(started)
			<-release
			return nil, nil
		}
		return runner.Run(ctx, args...)
	})}
	baseResult := make(chan []Resource, 1)
	go func() { rows, _ := d.ListBase(context.Background(), Containers); baseResult <- rows }()
	<-started
	d.InvalidateReadCache()
	close(release)
	base := <-baseResult
	_, _ = d.EnrichList(context.Background(), Containers, base)
	images, _ := d.ListBase(context.Background(), Images)
	got, _ := d.EnrichList(context.Background(), Images, images)
	if len(got[0].Usage.Containers) != 2 {
		t.Fatal("late pre-invalidation base proved false-unused", got)
	}
}

func TestSharedSnapshotOutlivesConsumerCancellation(t *testing.T) {
	runner := &snapshotRunner{started: make(chan struct{}), release: make(chan struct{})}
	defer close(runner.release)
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	base, _ := d.ListBase(context.Background(), Containers)
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { _, err := d.EnrichList(ctx, Containers, base); first <- err }()
	<-runner.started
	cancel()
	select {
	case err := <-first:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled consumer blocked")
	}
	second := make(chan []Resource, 1)
	go func() { rows, _ := d.EnrichList(context.Background(), Containers, base); second <- rows }()
	runner.release <- struct{}{}
	select {
	case got := <-second:
		if len(got) != 2 || !got[0].PortsKnown {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("second consumer blocked")
	}
	runner.mu.Lock()
	calls := runner.inspectCalls
	runner.mu.Unlock()
	if calls != 1 {
		t.Fatalf("consumer cancellation poisoned snapshot: %d inspect processes", calls)
	}
}
