package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"strings"
	"time"
)

// Shared across endpoint generations so even cancellation-resistant backends
// cannot start unbounded list/enrichment I/O during rapid navigation.
func acquireListSlot(ctx context.Context, gate chan struct{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		<-gate
		return err
	}
	return nil
}

// invalidateReads invalidates freshness, not resource authority: mutation backends
// still perform their own uncached target revalidation immediately before writes.
func (m *Model) invalidateReads() {
	if b, ok := m.backend.(interface{ InvalidateReadCache() }); ok {
		b.InvalidateReadCache()
	}
	for s := range m.completedAt {
		m.completedAt[s] = time.Time{}
	}
}
func (m *Model) postActionRefresh(s docker.Section) tea.Cmd {
	m.invalidateReads()
	if m.loading[s] {
		m.refreshAfter[s] = true
		return nil
	}
	return m.refresh(s)
}

// manualRefresh marks a user-requested read (r / Refresh button) so the bottom
// status area can show its calm progress text; background reads stay silent.
func (m *Model) manualRefresh(s docker.Section) tea.Cmd {
	m.manualRead[s] = true
	return m.postActionRefresh(s)
}

// finishRead closes a completed read cycle for s: the calm manual status text
// must not outlive its request. Queued refreshAfter cycles keep their marker.
func (m *Model) finishRead(s docker.Section) {
	m.manualRead[s] = false
	m.pendingBase[s] = nil
	m.enrichWait[s] = nil
}

func (m *Model) visitSection(s docker.Section) tea.Cmd {
	if s != m.section {
		m.modalID++
		if m.pollCancel != nil {
			m.pollCancel()
		}
		old := m.section
		if m.listCancel[old] != nil {
			m.listCancel[old]()
			m.listCancel[old] = nil
		}
		if m.loading[old] {
			m.completedAt[old] = time.Time{}
		}
		m.generation[old]++
		m.loading[old] = false
		m.enriching[old] = false
		m.finishRead(old)
		m.section = s
	}
	return m.refreshIfStale(s)
}

func (m *Model) refreshIfStale(s docker.Section) tea.Cmd {
	if (m.loaded[s] || m.loadFailures[s] > 0) && time.Since(m.completedAt[s]) < m.retryDelay(s) {
		return m.poll()
	}
	return m.refresh(s)
}

// SetRefreshInterval configures polling. Zero is manual-only; freshness still
// uses the positive transport default. Explicit settings survive endpoint switches.
// Call before starting the Bubble Tea program.
func (m *Model) SetRefreshInterval(interval time.Duration) {
	if interval < 0 {
		interval = 0
	}
	m.refreshConfigured = true
	m.refreshInterval = interval
	m.pollGeneration++
	if m.pollCancel != nil {
		m.pollCancel()
	}
}
func (m *Model) pollingEnabled() bool { return !m.refreshConfigured || m.refreshInterval > 0 }
func (m *Model) freshnessTTL() time.Duration {
	if m.refreshConfigured && m.refreshInterval > 0 {
		return m.refreshInterval
	}
	if strings.EqualFold(m.transport, "ssh") {
		return 10 * time.Second
	}
	return RefreshInterval
}

func (m *Model) poll() tea.Cmd {
	if !m.pollingEnabled() || m.pollPending != 0 {
		return nil
	}
	m.pollGeneration++
	generation, endpoint := m.pollGeneration, m.endpoint
	m.pollPending = generation
	ctx, cancel := context.WithCancel(m.sessionCtx)
	m.pollCancel = cancel
	delay := m.retryDelay(m.section)
	if remaining := delay - time.Since(m.completedAt[m.section]); remaining > 0 && remaining < delay {
		delay = remaining
	}
	deadline := time.Now().Add(delay)
	// Keep one pending timer, including while its cancellation message is in
	// transit. Fresh revisits reuse it; refresh cancels it without accumulating
	// sleeping tea.Tick commands. Its message recalculates the current deadline.
	return func() tea.Msg {
		defer cancel()
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
		return tickMsg{endpoint: endpoint, generation: generation}
	}
}

func (m *Model) completeRefresh(s docker.Section, err error) {
	m.completedAt[s] = time.Now()
	if err == nil {
		m.loadFailures[s] = 0
	} else if m.loadFailures[s] < 63 {
		m.loadFailures[s]++
	}
}

// Error retries are completion-relative, doubling to one minute (or the
// configured interval if longer). Explicit refresh never consults this delay.
func (m *Model) retryDelay(s docker.Section) time.Duration {
	delay := m.freshnessTTL()
	limit := max(time.Minute, delay)
	for i := uint8(0); i < m.loadFailures[s]; i++ {
		if delay >= limit-delay {
			return limit
		}
		delay *= 2
	}
	return delay
}

func (m *Model) emptyListText() string {
	if !m.loaded[m.section] {
		if m.loading[m.section] {
			return "Loading…"
		}
		if m.listErrors[m.section] != "" {
			return "List unavailable"
		}
		return "Not loaded"
	}
	return "No matching resources"
}
func (m *Model) refreshPolicyText() string {
	if !m.pollingEnabled() {
		return "manual refresh only"
	}
	return "auto-refresh " + m.freshnessTTL().String()
}

// Compare full authoritative identities, never abbreviated display IDs or keys alone.
func sameListIdentity(a, b []docker.Resource) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Key != b[i].Key || a[i].ID != b[i].ID || a[i].Target != b[i].Target || a[i].Name != b[i].Name {
			return false
		}
	}
	return true
}
