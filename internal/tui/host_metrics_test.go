package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestHostMetricsOptionalCapability(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	defer m.Close()
	if cmd := m.sampleHostMetrics(); cmd != nil {
		t.Fatal("unsupported backend scheduled metrics")
	}
	if got := m.hostMetricsText(); got != "" {
		t.Fatalf("unsupported backend changed header: %q", got)
	}
}

type metricsBackend struct {
	fakeBackend
	metrics func(context.Context) (docker.HostMetrics, error)
}

func (f *metricsBackend) HostMetrics(ctx context.Context) (docker.HostMetrics, error) {
	return f.metrics(ctx)
}

func TestHostMetricsTwoSamples(t *testing.T) {
	samples := []docker.HostMetrics{
		{CPUTotal: 100, CPUIdle: 50, MemoryTotal: 16 << 30, MemoryAvailable: 12 << 30},
		{CPUTotal: 200, CPUIdle: 125, MemoryTotal: 16 << 30, MemoryAvailable: 12 << 30},
	}
	f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) {
		s := samples[0]
		samples = samples[1:]
		return s, nil
	}}
	m := NewModel(context.Background(), f, "default", "endpoint")
	defer m.Close()
	_, timer := m.Update(m.sampleHostMetrics()())
	if timer == nil {
		t.Fatal("completion must schedule next sample")
	}
	if got := m.hostMetricsText(); !strings.Contains(got, "CPU —") || !strings.Contains(got, "RAM 4.0/16.0 GiB") {
		t.Fatalf("initial: %q", got)
	}
	_, cmd := m.Update(hostMetricsTickMsg{endpoint: m.endpoint, generation: m.metrics.generation})
	if cmd == nil {
		t.Fatal("tick did not start metrics")
	}
	m.Update(cmd())
	if got := m.hostMetricsText(); !strings.Contains(got, "CPU 25%") {
		t.Fatalf("second: %q", got)
	}
}
func TestHostMetricsInitCloseIndependent(t *testing.T) {
	started := make(chan context.Context, 1)
	f := &metricsBackend{metrics: func(ctx context.Context) (docker.HostMetrics, error) {
		started <- ctx
		<-ctx.Done()
		return docker.HostMetrics{}, ctx.Err()
	}}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.SetRefreshInterval(0)
	cmds, ok := m.Init()().(tea.BatchMsg)
	if !ok || len(cmds) != 2 {
		t.Fatalf("expected list and independent metrics commands: %T %#v", cmds, cmds)
	}
	result := make(chan tea.Msg, 1)
	go func() { result <- cmds[1]() }()
	var ctx context.Context
	select {
	case ctx = <-started:
	case <-time.After(time.Second):
		t.Fatal("metrics not scheduled")
	}
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > hostMetricsTimeout {
		t.Fatal("metrics context unbounded")
	}
	if m.sampleHostMetrics() != nil {
		t.Fatal("overlapping metrics request")
	}
	// Metrics never takes the resource list gate, even while both list slots are occupied.
	if len(m.listGate) != 0 {
		t.Fatal("metrics occupied list gate")
	}
	if got := cmds[0](); got == nil || f.lists != 1 {
		t.Fatal("metrics blocked list")
	}
	m.Close()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel metrics")
	}
	select {
	case msg := <-result:
		if _, cmd := m.Update(msg); cmd != nil {
			t.Fatal("closed model restarted metrics")
		}
	case <-time.After(time.Second):
		t.Fatal("metrics did not cancel")
	}
	if m.metrics.inFlight || m.metrics.waiting {
		t.Fatal("Close retained sampler state")
	}
}
func TestHostMetricsFailureBackoffUnsupported(t *testing.T) {
	if hostMetricsTimeout != 3*time.Second {
		t.Fatal("metrics deadline must be three seconds")
	}
	fail := errors.New("private diagnostics")
	f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) { return docker.HostMetrics{}, fail }}
	m := NewModel(context.Background(), f, "default", "endpoint")
	defer m.Close()
	for _, delay := range []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second} {
		m.Update(m.sampleHostMetrics()())
		if m.metrics.delay != delay {
			t.Fatalf("backoff %s want %s", m.metrics.delay, delay)
		}
		if got := m.hostMetricsText(); !strings.Contains(got, "CPU —") || !strings.Contains(got, "RAM —") || !strings.Contains(got, "unavailable") || strings.Contains(got, "private") {
			t.Fatal(got)
		}
	}
	fail = nil
	m.Update(m.sampleHostMetrics()())
	if m.metrics.delay != hostMetricsInterval {
		t.Fatal("success did not reset delay")
	}
	fail = docker.ErrHostMetricsUnsupported
	if _, cmd := m.Update(m.sampleHostMetrics()()); cmd != nil {
		t.Fatal("unsupported must stop polling")
	}
	if m.sampleHostMetrics() != nil {
		t.Fatal("unsupported restarted")
	}
}
func TestHostMetricsEndpointResetRejectsLateAndClearsSamples(t *testing.T) {
	f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) {
		return docker.HostMetrics{CPUTotal: 100, CPUIdle: 40, MemoryTotal: 8 << 30, MemoryAvailable: 4 << 30}, nil
	}}
	m := NewModel(context.Background(), f, "default", "endpoint")
	defer m.Close()
	stale := m.sampleHostMetrics()()
	m.Update(stale)
	timer := m.metrics.cancel
	next := docker.Docker{Exec: &recordingRunner{}, Endpoint: docker.Endpoint{Host: "unix:///example.test/new.sock"}}
	m.applyConnection(connectionResultMsg{next: next})
	timer() // the old endpoint timer may complete after switching.
	m.Update(stale)
	if m.metrics.hasPrevious || m.metrics.cpuValid || m.metrics.memoryValid {
		t.Fatal("endpoint kept previous host sample")
	}
}
func TestHostMetricsInvalidCountersAreUnavailable(t *testing.T) {
	cases := []struct {
		name        string
		first, next docker.HostMetrics
	}{
		{"zero", docker.HostMetrics{}, docker.HostMetrics{}},
		{"idle exceeds total", docker.HostMetrics{CPUTotal: 100, CPUIdle: 50}, docker.HostMetrics{CPUTotal: 101, CPUIdle: 102}},
		{"idle delta exceeds total delta", docker.HostMetrics{CPUTotal: 100, CPUIdle: 50}, docker.HostMetrics{CPUTotal: 110, CPUIdle: 80}},
		{"counter rollback", docker.HostMetrics{CPUTotal: 100, CPUIdle: 50}, docker.HostMetrics{CPUTotal: 90, CPUIdle: 40}},
		{"unchanged total", docker.HostMetrics{CPUTotal: 100, CPUIdle: 50}, docker.HostMetrics{CPUTotal: 100, CPUIdle: 50}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sample := tc.first
			sample.MemoryTotal = 16 << 30
			sample.MemoryAvailable = 8 << 30
			f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) { return sample, nil }}
			m := NewModel(context.Background(), f, "default", "endpoint")
			defer m.Close()
			m.Update(m.sampleHostMetrics()())
			sample = tc.next
			sample.MemoryTotal = 16 << 30
			sample.MemoryAvailable = 8 << 30
			m.Update(m.sampleHostMetrics()())
			if got := m.hostMetricsText(); !strings.Contains(got, "CPU —") || !strings.Contains(got, "unavailable") {
				t.Fatalf("invalid CPU presented current: %q", got)
			}
		})
	}
}

func TestHostMetricsFirstFailureAfterSuccessStartsAtFiveSeconds(t *testing.T) {
	fail := false
	f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) {
		if fail {
			return docker.HostMetrics{}, errors.New("offline")
		}
		return docker.HostMetrics{CPUTotal: 100, CPUIdle: 20, MemoryTotal: 1}, nil
	}}
	m := NewModel(context.Background(), f, "default", "endpoint")
	defer m.Close()
	m.Update(m.sampleHostMetrics()())
	fail = true
	m.Update(m.sampleHostMetrics()())
	if m.metrics.delay != 5*time.Second {
		t.Fatalf("first failure delay: %s", m.metrics.delay)
	}
}
func TestHostMetricsTimerCompletionRelativeAndCanceledOnClose(t *testing.T) {
	f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) {
		return docker.HostMetrics{CPUTotal: 100, CPUIdle: 50, MemoryTotal: 8 << 30, MemoryAvailable: 4 << 30}, nil
	}}
	m := NewModel(context.Background(), f, "default", "endpoint")
	defer m.Close()
	cmd := m.sampleHostMetrics()
	time.Sleep(20 * time.Millisecond)
	_, timer := m.Update(cmd())
	started := time.Now()
	tick := timer()
	if elapsed := time.Since(started); elapsed < hostMetricsInterval-100*time.Millisecond {
		t.Fatalf("timer not completion-relative: %s", elapsed)
	}
	_, cmd = m.Update(tick)
	if cmd == nil {
		t.Fatal("completed tick did not sample")
	}
	if _, duplicate := m.Update(tick); duplicate != nil {
		t.Fatal("duplicate tick scheduled overlapping request")
	}
	_, timer = m.Update(cmd())
	done := make(chan tea.Msg, 1)
	go func() { done <- timer() }()
	m.Close()
	select {
	case msg := <-done:
		if _, cmd := m.Update(msg); cmd != nil {
			t.Fatal("closed timer restarted")
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel timer")
	}
}

func TestHostMetricsStaleGenerationAndUnsignedBoundaries(t *testing.T) {
	sample := docker.HostMetrics{CPUTotal: 1, MemoryTotal: ^uint64(0), MemoryAvailable: 0}
	f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) { return sample, nil }}
	m := NewModel(context.Background(), f, "default", "endpoint")
	defer m.Close()
	old := m.sampleHostMetrics()()
	m.Update(old)
	sample.CPUTotal = ^uint64(0)
	m.Update(m.sampleHostMetrics()())
	if !m.metrics.cpuValid || m.metrics.cpu != 100 {
		t.Fatal("overflow in CPU delta", m.metrics.cpu)
	}
	before := m.hostMetricsText()
	m.Update(old)
	if before != m.hostMetricsText() {
		t.Fatal("stale same-endpoint generation changed current sample")
	}
	sample.MemoryTotal = 1
	sample.MemoryAvailable = ^uint64(0)
	m.Update(m.sampleHostMetrics()())
	if m.metrics.memoryValid || !strings.Contains(m.hostMetricsText(), "RAM —") {
		t.Fatal("memory unsigned underflow")
	}
}

func TestHostMetricsFailureClearsCPUHistory(t *testing.T) {
	sample := docker.HostMetrics{CPUTotal: 100, CPUIdle: 20, MemoryTotal: 16 << 30, MemoryAvailable: 8 << 30}
	var fail error
	f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) { return sample, fail }}
	m := NewModel(context.Background(), f, "default", "endpoint")
	defer m.Close()
	m.Update(m.sampleHostMetrics()())
	sample.CPUTotal = 200
	m.Update(m.sampleHostMetrics()())
	if !m.metrics.cpuValid {
		t.Fatal("missing CPU baseline")
	}
	fail = errors.New("private detail")
	m.Update(m.sampleHostMetrics()())
	if m.metrics.cpuValid || m.metrics.memoryValid || m.metrics.hasPrevious {
		t.Fatal("failure retained stale current sample")
	}
	fail = nil
	sample.CPUTotal = 300
	m.Update(m.sampleHostMetrics()())
	if m.metrics.cpuValid || !m.metrics.memoryValid {
		t.Fatal("recovery must start a new CPU pair")
	}
}
func TestHostMetricsEndpointSwitchCancelsActiveRequest(t *testing.T) {
	entered := make(chan context.Context, 1)
	f := &metricsBackend{metrics: func(ctx context.Context) (docker.HostMetrics, error) {
		entered <- ctx
		<-ctx.Done()
		return docker.HostMetrics{CPUTotal: 123, MemoryTotal: 456}, nil
	}}
	m := NewModel(context.Background(), f, "default", "old")
	defer m.Close()
	done := make(chan tea.Msg, 1)
	cmd := m.sampleHostMetrics()
	go func() { done <- cmd() }()
	var ctx context.Context
	select {
	case ctx = <-entered:
	case <-time.After(time.Second):
		t.Fatal("sample not started")
	}
	generation := m.metrics.generation
	next := docker.Docker{Exec: &recordingRunner{}, Endpoint: docker.Endpoint{Host: "unix:///example.test/new.sock"}}
	m.applyConnection(connectionResultMsg{next: next})
	if m.metrics.generation <= generation {
		t.Fatal("switch did not increment metrics generation")
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("endpoint switch did not cancel metrics")
	}
	select {
	case msg := <-done:
		m.Update(msg)
	case <-time.After(time.Second):
		t.Fatal("old endpoint did not stop")
	}
	if m.metrics.hasPrevious || m.metrics.memoryValid {
		t.Fatal("late endpoint sample published")
	}
}
