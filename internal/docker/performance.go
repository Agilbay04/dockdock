package docker

import (
	"sync"
	"time"
)

// Private opt-in diagnostics for package tests/benchmarks. Fixed counters only:
// never argv, endpoint/context identity, output, environment, labels, or errors.
// No file writes or stderr output (which would corrupt the terminal UI).
type perfPhase uint8

const (
	phaseProcess perfPhase = iota
	phaseBaseList
	phaseEnrichment
	phaseSnapshot
	phaseCount
)

type phaseMeasurement struct{ Calls, Errors, Nanoseconds uint64 }
type performanceSnapshot struct {
	Phases                              [phaseCount]phaseMeasurement
	CacheHits, CacheMisses, SharedWaits uint64
}
type performance struct {
	mu   sync.Mutex
	data performanceSnapshot
}

func (p *performance) begin(phase perfPhase) func(error) {
	if p == nil {
		return func(error) {}
	}
	started := time.Now()
	return func(err error) {
		p.mu.Lock()
		sample := &p.data.Phases[phase]
		sample.Calls++
		if err != nil {
			sample.Errors++
		}
		sample.Nanoseconds += uint64(time.Since(started))
		p.mu.Unlock()
	}
}
func (d Docker) performance() *performance {
	if d.reads == nil {
		return nil
	}
	return d.reads.perf
}
func (p *performance) cache(hit bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if hit {
		p.data.CacheHits++
	} else {
		p.data.CacheMisses++
	}
}
func (p *performance) shared() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.data.SharedWaits++
	p.mu.Unlock()
}
func (p *performance) snapshot() performanceSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data
}
