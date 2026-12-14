package docker

import (
	"context"
	"sync"
	"time"
)

// Snapshots are read-only hints for at most two seconds, not authority for
// Prepare/Execute. List and mutation revalidation deliberately bypass them.
const readSnapshotTTL = 2 * time.Second

type readFlight struct {
	endpoint Endpoint
	done     chan struct{}
	cancel   context.CancelFunc
	meta     map[string]containerMetadata
	err      error
	invalid  bool // guarded by readState.mu
}

type readState struct {
	mu           sync.Mutex
	perf         *performance // opt-in tests/benchmarks only, fixed numeric diagnostics
	endpoint     Endpoint
	meta         map[string]containerMetadata
	completed    time.Time
	flight       *readFlight
	generation   uint64
	baseEndpoint Endpoint
	baseIDs      []string
	baseAt       time.Time
}

// InvalidateReadCache discards display hints after any mutation, including
// uncertain outcomes. It is safe on zero-value/literal Docker sessions.
func (d Docker) InvalidateReadCache() {
	if d.reads == nil {
		return
	}
	d.reads.mu.Lock()
	d.reads.meta = nil
	d.reads.baseIDs = nil
	d.reads.generation++
	if f := d.reads.flight; f != nil {
		f.invalid = true
		f.cancel()
	}
	d.reads.mu.Unlock()
}

// Base-list provenance permits reusing a complete fresh list without allowing
// a caller's filtered/synthetic row slice to establish image-unused inference.
func (d Docker) baseEpoch() uint64 {
	if d.reads == nil {
		return 0
	}
	d.reads.mu.Lock()
	defer d.reads.mu.Unlock()
	return d.reads.generation
}
func (d Docker) rememberBase(rows []Resource, epoch uint64) {
	if d.reads == nil || len(rows) > 4096 {
		return
	}
	d.reads.mu.Lock()
	defer d.reads.mu.Unlock()
	if d.reads.generation != epoch {
		return
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	d.reads.baseIDs, d.reads.baseEndpoint, d.reads.baseAt = ids, d.Endpoint, time.Now()
}

// Caller holds mu. An empty but authoritative list uses non-nil baseIDs.
func (r *readState) matchesBase(endpoint Endpoint, rows []Resource) bool {
	if r.baseIDs == nil || r.baseEndpoint != endpoint || time.Since(r.baseAt) >= readSnapshotTTL || len(r.baseIDs) != len(rows) {
		return false
	}
	for i, row := range rows {
		if row.ID != r.baseIDs[i] {
			return false
		}
	}
	return true
}

func (d Docker) collectSnapshot(ctx context.Context, seed []Resource) (result map[string]containerMetadata, snapshotErr error) {
	finish := d.performance().begin(phaseSnapshot)
	defer func() { finish(snapshotErr) }()
	if seed == nil {
		var err error
		seed, err = d.ListBase(ctx, Containers)
		if err != nil {
			return nil, err
		}
	}
	return d.containerMetadata(ctx, seed)
}

func (d Docker) readSnapshot(ctx context.Context, seed []Resource) (map[string]containerMetadata, error) {
	state := d.reads
	if state == nil {
		state = &readState{}
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state.mu.Lock()
		if state.endpoint != d.Endpoint {
			state.meta = nil
		}
		if state.endpoint == d.Endpoint && state.meta != nil && time.Since(state.completed) < readSnapshotTTL {
			meta := state.meta
			state.perf.cache(true)
			state.mu.Unlock()
			return meta, nil
		}
		f := state.flight
		if f != nil && (f.endpoint != d.Endpoint || f.invalid) {
			// Do not fan out when a copied session's endpoint changes. Wait for the
			// cancelled old collection to finish before starting the new endpoint.
			f.invalid = true
			f.cancel()
			state.meta = nil
			state.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-f.done:
			}
			continue
		}
		if f == nil {
			if seed != nil && !state.matchesBase(d.Endpoint, seed) {
				seed = nil
			}
			state.perf.cache(false)
			// A consumer's timeout/cancellation must not poison other consumers. The
			// one shared collector has its own whole-snapshot deadline and no values
			// or cancellation inherited from a UI request.
			collectCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			f = &readFlight{endpoint: d.Endpoint, done: make(chan struct{}), cancel: cancel}
			state.flight = f
			captured := append([]Resource(nil), seed...)
			if seed != nil && captured == nil {
				captured = []Resource{}
			}
			go func() {
				meta, err := d.collectSnapshot(collectCtx, captured)
				if collectCtx.Err() != nil {
					err = collectCtx.Err()
				}
				cancel()
				state.mu.Lock()
				if f.invalid {
					meta, err = nil, context.Canceled
				}
				f.meta, f.err = meta, err
				if err == nil {
					state.endpoint, state.meta, state.completed = d.Endpoint, meta, time.Now()
				}
				state.flight = nil
				close(f.done)
				state.mu.Unlock()
			}()
		} else {
			state.perf.shared()
		}
		state.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.done:
			return f.meta, f.err
		}
	}
}
