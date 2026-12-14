package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
)

// Host sampling is independent of resource --refresh-interval (including zero).
const hostMetricsInterval = 5 * time.Second
const hostMetricsTimeout = 3 * time.Second

type hostMetricsProvider interface {
	HostMetrics(context.Context) (docker.HostMetrics, error)
}
type hostMetricsState struct {
	failures                                        uint8
	delay                                           time.Duration
	unsupported                                     bool
	generation                                      uint64
	inFlight, waiting                               bool
	cancel                                          context.CancelFunc
	gate                                            chan struct{}
	previous                                        docker.HostMetrics
	hasPrevious, cpuValid, memoryValid, unavailable bool
	cpu                                             float64
	sample                                          docker.HostMetrics
}
type hostMetricsMsg struct {
	endpoint   string
	generation uint64
	sample     docker.HostMetrics
	err        error
}
type hostMetricsTickMsg struct {
	endpoint   string
	generation uint64
}

func (m *Model) sampleHostMetrics() tea.Cmd {
	provider, ok := m.backend.(hostMetricsProvider)
	if !ok || m.closed || m.metrics.inFlight || m.metrics.unsupported {
		return nil
	}
	s := &m.metrics
	if s.cancel != nil {
		s.cancel()
	}
	if s.gate == nil {
		s.gate = make(chan struct{}, 1)
	}
	s.generation++
	s.inFlight, s.waiting = true, false
	endpoint, generation, gate := m.endpoint, s.generation, s.gate
	ctx, cancel := context.WithTimeout(m.ctx, hostMetricsTimeout)
	s.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		if err := acquireListSlot(ctx, gate); err != nil {
			return hostMetricsMsg{endpoint: endpoint, generation: generation, err: err}
		}
		defer func() { <-gate }()
		sample, err := provider.HostMetrics(ctx)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return hostMetricsMsg{endpoint: endpoint, generation: generation, sample: sample, err: err}
	}
}

func (m *Model) completeHostMetrics(msg hostMetricsMsg) tea.Cmd {
	s := &m.metrics
	if m.closed || msg.endpoint != m.endpoint || msg.generation != s.generation || !s.inFlight {
		return nil
	}
	s.inFlight = false
	s.cpuValid, s.memoryValid = false, false
	s.unavailable = msg.err != nil
	if msg.err != nil {
		if s.failures == 0 {
			s.delay = hostMetricsInterval
		} else {
			s.delay = min(2*s.delay, time.Minute)
		}
		if s.failures < 63 {
			s.failures++
		}
	} else {
		s.delay = hostMetricsInterval
		s.failures = 0
	}
	s.unsupported = errors.Is(msg.err, docker.ErrHostMetricsUnsupported)
	if msg.err != nil {
		s.hasPrevious = false
		s.sample = docker.HostMetrics{}
	} else {
		v := msg.sample
		s.sample = v
		s.memoryValid = v.MemoryTotal > 0 && v.MemoryAvailable <= v.MemoryTotal
		validCPU := v.CPUTotal > 0 && v.CPUIdle <= v.CPUTotal
		if validCPU && s.hasPrevious && v.CPUTotal > s.previous.CPUTotal && v.CPUIdle >= s.previous.CPUIdle {
			total, idle := v.CPUTotal-s.previous.CPUTotal, v.CPUIdle-s.previous.CPUIdle
			if idle <= total {
				s.cpu = 100 * (float64(total-idle) / float64(total))
				s.cpuValid = true
			}
		}
		s.unavailable = !validCPU || !s.memoryValid || (s.hasPrevious && !s.cpuValid)
		s.previous = v
		s.hasPrevious = validCPU
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.unsupported {
		s.waiting = false
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	s.cancel = cancel
	s.waiting = true
	endpoint, generation := m.endpoint, s.generation
	deadline := time.Now().Add(s.delay)
	return func() tea.Msg {
		defer cancel()
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
		return hostMetricsTickMsg{endpoint: endpoint, generation: generation}
	}
}

func (m *Model) resetHostMetrics() {
	s := &m.metrics
	if s.cancel != nil {
		s.cancel()
	}
	m.metrics = hostMetricsState{generation: s.generation + 1, gate: s.gate}
}

func (m *Model) hostMetricsText() string {
	if _, ok := m.backend.(hostMetricsProvider); !ok {
		return ""
	}
	cpu, ram := "—", "—"
	if m.metrics.cpuValid {
		cpu = fmt.Sprintf("%.0f%%", m.metrics.cpu)
	}
	if m.metrics.memoryValid {
		v := m.metrics.sample
		ram = fmt.Sprintf("%.1f/%.1f GiB", float64(v.MemoryTotal-v.MemoryAvailable)/(1<<30), float64(v.MemoryTotal)/(1<<30))
	}
	text := "HOST ▦ CPU " + cpu + "   ▤ RAM " + ram
	if m.metrics.unavailable {
		text += " · unavailable"
	}
	return text
}
