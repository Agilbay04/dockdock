package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

// scriptBackend is a progressive backend whose metadata pass is scripted per
// call, so tests can pin what each enrichment returns or when it completes.
type scriptBackend struct {
	fakeBackend
	enrich func(ctx context.Context, call int, rows []docker.Resource) ([]docker.Resource, error)
	calls  int
}

func (b *scriptBackend) ListBase(_ context.Context, _ docker.Section) ([]docker.Resource, error) {
	return append([]docker.Resource(nil), b.rows...), nil
}

func (b *scriptBackend) EnrichList(ctx context.Context, _ docker.Section, rows []docker.Resource) ([]docker.Resource, error) {
	b.calls++
	return b.enrich(ctx, b.calls, rows)
}

// runLoad drives one full background load chain (list plus any metadata
// follow-up) until the section settles, without touching internal message
// types or wall-clock timers.
func runLoad(m *Model) {
	_, cmd := m.Update(m.refresh(m.section)())
	for cmd != nil && (m.loading[m.section] || !m.loaded[m.section]) {
		next := cmd()
		if _, tick := next.(tickMsg); tick {
			return
		}
		_, cmd = m.Update(next)
	}
}

func calmBadges(text string) []string {
	var found []string
	for _, badge := range []string{"LOADING", "REFRESHING", "METADATA", "WORKING", "UNAVAILABLE"} {
		if strings.Contains(text, badge) {
			found = append(found, badge)
		}
	}
	return found
}

func TestReadPathShowsNoRefreshBadges(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	check := func(phase string) {
		t.Helper()
		text := ansi.Strip(m.View().Content)
		if badges := calmBadges(text); len(badges) != 0 {
			t.Fatalf("%s: read path shows %q badge: %s", phase, badges, text)
		}
		if !strings.Contains(text, "CONNECTED") {
			t.Fatalf("%s: connection state lost: %s", phase, text)
		}
	}
	check("never loaded")
	if text := ansi.Strip(m.View().Content); strings.Contains(text, "No matching resources") {
		t.Fatal("never-loaded UI looks like a successful empty list", text)
	}
	cmd := m.refresh(docker.Containers)
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "Loading…") {
		t.Fatal("first load must keep the Loading… empty text", text)
	}
	check("in flight")
	m.Update(cmd())
	check("loaded")
}

func TestManualRefreshStatusIsCalmAndBackgroundReadsAreSilent(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	m.Update(m.refresh(docker.Containers)())
	// A silent background poll must leave no visible trace at all.
	m.completedAt[docker.Containers] = time.Now().Add(-time.Minute)
	_, tick := m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
	if strings.Contains(ansi.Strip(m.View().Content), "refreshing…") {
		t.Fatal("background read shows manual refresh text")
	}
	_, _ = m.Update(tick())
	if strings.Contains(ansi.Strip(m.View().Content), "refreshing…") {
		t.Fatal("background read completion shows manual refresh text")
	}
	// A manual refresh announces itself with small calm status text only.
	cmd := key(m, "r")
	if cmd == nil {
		t.Fatal("manual refresh not dispatched")
	}
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "refreshing…") {
		t.Fatal("manual refresh missing calm status text", text)
	}
	if strings.Contains(text, "REFRESHING") {
		t.Fatal("manual refresh shows a bright badge", text)
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "refreshing…") || strings.Contains(text, "REFRESHING") {
		t.Fatal("legacy status line not calm during manual refresh", text)
	}
	m.Update(cmd())
	if strings.Contains(ansi.Strip(m.View().Content), "refreshing…") {
		t.Fatal("completed manual refresh leaves status text behind")
	}
}

func TestStateBadgeKeptOnlyForMutationAndListError(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	if !strings.Contains(ansi.Strip(m.View().Content), "CONNECTED") {
		t.Fatal("connection badge lost")
	}
	m.listErrors[docker.Containers] = "daemon unavailable"
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "UNAVAILABLE") {
		t.Fatal("list error badge lost", text)
	}
	m.listErrors[docker.Containers] = ""
	m.busy = true
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "WORKING") {
		t.Fatal("mutation badge lost", text)
	}
	m.busy = false
	m.loading[docker.Containers] = true
	m.enriching[docker.Containers] = true
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "CONNECTED") {
		t.Fatal("read activity replaced connection badge", text)
	}
	if badges := calmBadges(text); len(badges) != 0 {
		t.Fatal("read activity shows badges", badges)
	}
}

func TestProgressiveRefreshKeepsDisplayedRowsUntilMetadataCompletes(t *testing.T) {
	release := make(chan struct{})
	b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	b.enrich = func(_ context.Context, call int, rows []docker.Resource) ([]docker.Resource, error) {
		out := append([]docker.Resource(nil), rows...)
		for i := range out {
			out[i].Summary = fmt.Sprintf("enriched-v%d", call)
		}
		if call > 1 {
			<-release
		}
		return out, nil
	}
	m := NewModel(context.Background(), b, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	runLoad(m)
	if m.current().Summary != "enriched-v1" {
		t.Fatal("first load did not publish enriched rows", m.current())
	}
	before := m.View().Content
	_, second := m.Update(m.refresh(m.section)())
	if m.current().Summary != "enriched-v1" {
		t.Fatal("progressive refresh degraded displayed rows to base values", m.current())
	}
	if text := m.View().Content; text != before {
		t.Fatal("same-identity refresh changed the rendered view mid-flight")
	}
	close(release)
	m.Update(second())
	if m.current().Summary != "enriched-v2" {
		t.Fatal("enriched rows not published after metadata completed", m.current())
	}
	if strings.Contains(ansi.Strip(m.View().Content), "enriched-v1") {
		t.Fatal("stale rows survived completed enrichment")
	}
}

func TestEnrichmentErrorDropsStaleMetadataWithQuietPlaceholders(t *testing.T) {
	b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	b.enrich = func(_ context.Context, call int, rows []docker.Resource) ([]docker.Resource, error) {
		if call > 1 {
			return nil, errors.New("metadata exploded")
		}
		out := append([]docker.Resource(nil), rows...)
		for i := range out {
			out[i].Summary = "enriched-v1"
		}
		return out, nil
	}
	m := NewModel(context.Background(), b, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	runLoad(m)
	_, second := m.Update(m.refresh(m.section)())
	m.Update(second())
	text := ansi.Strip(m.View().Content)
	if strings.Contains(text, "enriched-v1") {
		t.Fatal("enrichment error left stale metadata displayed as current")
	}
	for _, want := range []string{"Health: —", "Ports: —", "metadata exploded"} {
		if !strings.Contains(text, want) {
			t.Fatal("missing quiet placeholder or error note:", want)
		}
	}
	if strings.Contains(text, "Health: unknown") || strings.Contains(text, "Ports: Unknown") {
		t.Fatal("unknown metadata rendered as loud values")
	}
}

func TestIdentityChangePublishesBaseRowsEarlyWithQuietPending(t *testing.T) {
	release := make(chan struct{})
	b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	b.enrich = func(_ context.Context, call int, rows []docker.Resource) ([]docker.Resource, error) {
		out := append([]docker.Resource(nil), rows...)
		for i := range out {
			out[i].Summary = fmt.Sprintf("enriched-v%d", call)
		}
		if call > 1 {
			<-release
		}
		return out, nil
	}
	m := NewModel(context.Background(), b, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	runLoad(m)
	b.rows = []docker.Resource{{Kind: docker.Containers, Key: "zzz999", ID: "zzz999", Target: "zzz999", Name: "newcomer", State: "running"}}
	_, second := m.Update(m.refresh(m.section)())
	if len(m.rows[m.section]) != 1 || m.current().Name != "newcomer" {
		t.Fatal("identity-set change must publish the new base rows early", m.rows[m.section])
	}
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "loading metadata…") {
		t.Fatal("changed rows lack the quiet pending subline")
	}
	if strings.Contains(text, "Health: unknown") || strings.Contains(text, "Ports: Unknown") {
		t.Fatal("pending base rows render loud unknown values")
	}
	close(release)
	m.Update(second())
	if !strings.Contains(ansi.Strip(m.View().Content), "enriched-v2") {
		t.Fatal("metadata for changed rows did not publish")
	}
}

// releaseOnce closes ch unless it is already closed.
func releaseOnce(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func TestFastEnrichmentPublishesAtomicallyWithoutPendingText(t *testing.T) {
	b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	b.enrich = func(_ context.Context, _ int, rows []docker.Resource) ([]docker.Resource, error) {
		out := append([]docker.Resource(nil), rows...)
		for i := range out {
			out[i].Summary = "enriched-v1"
		}
		return out, nil
	}
	m := NewModel(context.Background(), b, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	_, cmd := m.Update(m.refresh(m.section)())
	if len(m.rows[m.section]) != 0 {
		t.Fatal("first load published base rows before the hold expired")
	}
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "Loading…") || strings.Contains(text, "loading metadata…") {
		t.Fatal("held first load must keep the quiet Loading… empty text")
	}
	msg := cmd()
	_, follow := m.Update(msg)
	if m.loading[m.section] && follow != nil {
		m.Update(follow())
	}
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "enriched-v1") {
		t.Fatal("fast metadata did not publish its rows")
	}
	if strings.Contains(text, "loading metadata…") || strings.Contains(text, "Metadata: loading…") {
		t.Fatal("fast systems must never see pending metadata text")
	}
}

func TestHoldExpiryPublishesBaseRowsWithQuietPendingSubline(t *testing.T) {
	release := make(chan struct{})
	defer releaseOnce(release)
	b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	b.enrich = func(ctx context.Context, _ int, rows []docker.Resource) ([]docker.Resource, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		out := append([]docker.Resource(nil), rows...)
		for i := range out {
			out[i].Summary = "enriched-v1"
		}
		return out, nil
	}
	m := NewModel(context.Background(), b, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	_, cmd := m.Update(m.refresh(m.section)())
	if len(m.rows[m.section]) != 0 {
		t.Fatal("first load published base rows before the hold expired")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("publication hold never produced a message")
	}
	_, follow := m.Update(msg)
	if len(m.rows[m.section]) != 2 || m.current().Summary == "enriched-v1" {
		t.Fatal("hold expiry did not publish the pending base rows", m.rows[m.section])
	}
	text := ansi.Strip(m.View().Content)
	for _, want := range []string{"loading metadata…", "Metadata: loading…", "Health: —"} {
		if !strings.Contains(text, want) {
			t.Fatal("held base rows lack quiet pending presentation:", want, text)
		}
	}
	if strings.Contains(text, "Health: unknown") || strings.Contains(text, "Ports: Unknown") {
		t.Fatal("pending base rows render loud unknown values")
	}
	if follow == nil {
		t.Fatal("metadata completion lost after hold expiry")
	}
	releaseOnce(release)
	m.Update(follow())
	text = ansi.Strip(m.View().Content)
	if !strings.Contains(text, "enriched-v1") || strings.Contains(text, "loading metadata…") {
		t.Fatal("metadata did not replace the held base rows")
	}
}

func TestStaleHoldPublicationIsRejected(t *testing.T) {
	for _, tamper := range []string{"generation", "identity", "endpoint"} {
		t.Run(tamper, func(t *testing.T) {
			release := make(chan struct{})
			defer releaseOnce(release)
			b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
			b.enrich = func(ctx context.Context, _ int, rows []docker.Resource) ([]docker.Resource, error) {
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return append([]docker.Resource(nil), rows...), nil
			}
			m := NewModel(context.Background(), b, "local", "endpoint")
			defer m.Close()
			_, cmd := m.Update(m.refresh(m.section)())
			if len(m.rows[m.section]) != 0 {
				t.Fatal("first load published base rows before the hold expired")
			}
			done := make(chan tea.Msg, 1)
			go func() { done <- cmd() }()
			var msg tea.Msg
			select {
			case msg = <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("publication hold never produced a message")
			}
			switch tamper {
			case "generation":
				m.generation[m.section]++
			case "identity":
				m.pendingBase[m.section][0].ID = "replacement-full-id"
			case "endpoint":
				m.endpoint = "other"
			}
			_, follow := m.Update(msg)
			if follow != nil {
				t.Fatal("stale hold publication was accepted")
			}
			if len(m.rows[m.section]) != 0 {
				t.Fatal("stale hold published rows")
			}
		})
	}
}

func TestSilentPollCycleWithIdenticalRowsRendersByteIdenticalView(t *testing.T) {
	quiet := func(t *testing.T, m *Model, before string) {
		t.Helper()
		if got := m.View().Content; got != before {
			t.Fatal("silent refresh cycle changed the rendered view")
		}
		if strings.Contains(before, "refreshing…") {
			t.Fatal("background cycle carries manual status text")
		}
	}
	t.Run("progressive", func(t *testing.T) {
		enriched := fixtureRows()
		for i := range enriched {
			enriched[i].Summary = "enriched"
			enriched[i].Health = "healthy"
			enriched[i].PortsKnown = true
		}
		b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
		b.enrich = func(_ context.Context, _ int, _ []docker.Resource) ([]docker.Resource, error) {
			return append([]docker.Resource(nil), enriched...), nil
		}
		m := NewModel(context.Background(), b, "local", "endpoint")
		defer m.Close()
		m.width, m.height = 140, 40
		runLoad(m)
		before := m.View().Content
		m.completedAt[m.section] = time.Now().Add(-time.Minute)
		_, tick := m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
		_, enrich := m.Update(tick())
		quiet(t, m, before)
		m.Update(enrich())
		quiet(t, m, before)
	})
	t.Run("plain", func(t *testing.T) {
		f := &fakeBackend{rows: fixtureRows()}
		m := NewModel(context.Background(), f, "local", "endpoint")
		defer m.Close()
		m.width, m.height = 140, 40
		runLoad(m)
		before := m.View().Content
		m.completedAt[m.section] = time.Now().Add(-time.Minute)
		_, tick := m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
		_, _ = m.Update(tick())
		quiet(t, m, before)
	})
}
