package tui

import (
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type progressiveBackend struct {
	fakeBackend
	enrichStarted chan struct{}
	release       chan struct{}
}

func (f *progressiveBackend) ListBase(_ context.Context, _ docker.Section) ([]docker.Resource, error) {
	return append([]docker.Resource(nil), f.rows...), nil
}
func (f *progressiveBackend) EnrichList(ctx context.Context, _ docker.Section, rows []docker.Resource) ([]docker.Resource, error) {
	close(f.enrichStarted)
	select {
	case <-f.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	rows = append([]docker.Resource(nil), rows...)
	rows[0].Summary = "enriched"
	rows[0].ImageID = "sha256:metadata-image"
	return rows, nil
}
func TestFreshRevisitDoesNotReloadButManualDoes(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.Update(m.refresh(docker.Containers)())
	key(m, "3")
	key(m, "1")
	if m.loading[docker.Containers] {
		t.Fatal("fresh revisit started redundant list")
	}
	key(m, "1")
	if m.loading[docker.Containers] {
		t.Fatal("same section started redundant list")
	}
	cmd := key(m, "r")
	if cmd == nil {
		t.Fatal("manual refresh must force fresh data")
	}
	m.Update(cmd())
	if f.lists != 2 {
		t.Fatal("manual refresh did not reach backend", f.lists)
	}
}

func TestSlowCompletionDoesNotImmediatelyRepoll(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.Update(m.refresh(docker.Containers)())
	m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
	if m.loading[docker.Containers] {
		t.Fatal("timer immediately repolled completed list")
	}
}

func TestManualOnlyNeverPollsAndKeepsPositiveFreshness(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.SetRefreshInterval(0)
	_, cmd := m.Update(m.refresh(docker.Containers)())
	if cmd != nil {
		t.Fatal("manual-only completion scheduled timer")
	}
	_, cmd = m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
	if cmd != nil || m.loading[docker.Containers] {
		t.Fatal("disabled polling accepted timer")
	}
	if m.freshnessTTL() <= 0 {
		t.Fatal("manual-only mode needs positive freshness TTL")
	}
	if key(m, "1") != nil {
		t.Fatal("manual-only fresh revisit reloaded")
	}
	if key(m, "r") == nil {
		t.Fatal("manual refresh disabled")
	}
}

func TestAdaptiveRefreshDefaultsAndExplicitOverride(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	if m.freshnessTTL() != 3*time.Second {
		t.Fatal("local default")
	}
	m.transport = "ssh"
	if m.freshnessTTL() != 10*time.Second {
		t.Fatal("SSH default")
	}
	m.SetRefreshInterval(5 * time.Second)
	m.transport = "local"
	if m.freshnessTTL() != 5*time.Second {
		t.Fatal("explicit override lost after switch")
	}
}

func TestLateEnrichmentDiscardedAfterNavigationAndReturn(t *testing.T) {
	f := &progressiveBackend{fakeBackend: fakeBackend{rows: fixtureRows()}, enrichStarted: make(chan struct{}), release: make(chan struct{})}
	close(f.release)
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	_, cmd := m.Update(m.refresh(docker.Containers)())
	late := cmd()
	key(m, "3")
	key(m, "1")
	m.Update(late)
	if m.current().Summary == "enriched" {
		t.Fatal("late enrichment accepted after navigating away and back")
	}
}

func TestInitialLoadingCachedRefreshingAndMetadataAreDistinct(t *testing.T) {
	b := &scriptBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	b.enrich = func(_ context.Context, _ int, rows []docker.Resource) ([]docker.Resource, error) {
		out := append([]docker.Resource(nil), rows...)
		for i := range out {
			out[i].Summary = "enriched"
		}
		return out, nil
	}
	m := NewModel(context.Background(), b, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	if text := ansi.Strip(m.View().Content); strings.Contains(text, "No matching resources") || !strings.Contains(text, "? loaded") {
		t.Fatal("never-loaded UI looks like successful empty list", text)
	}
	cmd := m.refresh(docker.Containers)
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "Loading…") {
		t.Fatal("initial load not distinguished")
	}
	_, enrich := m.Update(cmd())
	_, follow := m.Update(enrich())
	if m.loading[docker.Containers] && follow != nil {
		m.Update(follow())
	}
	if text := ansi.Strip(m.View().Content); strings.Contains(text, "Loading…") || !strings.Contains(text, "2 loaded") {
		t.Fatal("completed first load not distinguished", text)
	}
	// Cached background refreshes stay silent; manual ones speak calmly.
	m.completedAt[docker.Containers] = time.Now().Add(-time.Minute)
	bg := m.refresh(docker.Containers)
	if text := ansi.Strip(m.View().Content); strings.Contains(text, "refreshing…") {
		t.Fatal("cached refresh not silent", text)
	}
	_, next := m.Update(bg())
	for next != nil && m.loading[docker.Containers] {
		_, next = m.Update(next())
	}
	if cmd := key(m, "r"); cmd == nil {
		t.Fatal("manual refresh lost")
	}
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "refreshing…") {
		t.Fatal("manual refresh not distinguished from cached refresh", text)
	}
}

type invalidatingBackend struct {
	fakeBackend
	events []string
}

func (f *invalidatingBackend) InvalidateReadCache() { f.events = append(f.events, "invalidate") }
func (f *invalidatingBackend) List(ctx context.Context, s docker.Section) ([]docker.Resource, error) {
	f.events = append(f.events, "list")
	return f.fakeBackend.List(ctx, s)
}
func TestPostActionInvalidatesBeforeAndAfterOldInflightRead(t *testing.T) {
	f := &invalidatingBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.Update(m.refresh(docker.Containers)())
	old := m.refresh(docker.Containers)
	a, _ := docker.NewAction("start", fixtureRows()[0], m.endpoint)
	_, cmd := m.Update(actionMsg{action: a})
	if cmd != nil {
		t.Fatal("mutation refresh overlapped old read")
	}
	if len(f.events) < 2 || f.events[1] != "invalidate" {
		t.Fatal("mutation did not invalidate backend immediately", f.events)
	}
	_, cmd = m.Update(old())
	if cmd == nil {
		t.Fatal("authoritative queued refresh dropped")
	}
	m.Update(cmd())
	if strings.Join(f.events, ",") != "list,invalidate,list,invalidate,list" {
		t.Fatal("old read can rewarm stale backend cache", f.events)
	}
}

func TestManualRefreshCoalescesBehindInflightAndBypassesReadCache(t *testing.T) {
	f := &invalidatingBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	old := m.refresh(docker.Containers)
	if key(m, "r") != nil || key(m, "r") != nil {
		t.Fatal("manual request overlapped inflight read")
	}
	_, cmd := m.Update(old())
	if cmd == nil || !m.loading[docker.Containers] {
		t.Fatal("forced manual request was lost")
	}
	m.Update(cmd())
	if f.lists != 2 {
		t.Fatal("manual refresh did not coalesce", f.lists)
	}
	if f.events[len(f.events)-2] != "invalidate" {
		t.Fatal("manual refresh reused cached read", f.events)
	}
}

func TestPaneSuppressesBackgroundTablePolling(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{rows: fixtureRows()}, "local", "endpoint")
	defer m.Close()
	m.Update(m.refresh(docker.Containers)())
	m.completedAt[docker.Containers] = time.Now().Add(-time.Minute)
	m.pane.mode = "detail"
	m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
	if m.loading[docker.Containers] {
		t.Fatal("background table polling competes with open pane")
	}
}

type blockingListBackend struct {
	fakeBackend
	started chan struct{}
	release chan struct{}
}

func (f *blockingListBackend) List(context.Context, docker.Section) ([]docker.Resource, error) {
	f.started <- struct{}{}
	<-f.release
	return nil, nil
}
func TestListWorkHasGlobalConcurrencyBound(t *testing.T) {
	f := &blockingListBackend{started: make(chan struct{}, 3), release: make(chan struct{})}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	defer close(f.release)
	for _, s := range []docker.Section{docker.Containers, docker.Images} {
		cmd := m.refresh(s)
		go cmd()
		select {
		case <-f.started:
		case <-time.After(time.Second):
			t.Fatal("list not started")
		}
	}
	cmd := m.refresh(docker.Volumes)
	go cmd()
	select {
	case <-f.started:
		t.Fatal("more than two list jobs reached backend concurrently")
	case <-time.After(30 * time.Millisecond):
	}
}

func TestFreshRevisitKeepsPollingAliveAfterCancellingOtherSection(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{rows: fixtureRows()}, "local", "endpoint")
	defer m.Close()
	_, timer := m.Update(m.refresh(docker.Containers)())
	key(m, "3")
	cmd := key(m, "1")
	if cmd != nil || m.loading[docker.Containers] {
		t.Fatal("fresh revisit must reuse the single pending timer without reloading")
	}
	// Navigation cancelled the previous poll. Consume that real command's
	// cancellation message and require a replacement, rather than accumulating
	// another sleeping timer on every fresh revisit.
	_, timer = m.Update(timer())
	if timer == nil {
		t.Fatal("fresh revisit lost polling after cancelled timer completed")
	}
	m.completedAt[docker.Containers] = time.Now().Add(-time.Minute)
	_, cmd = m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
	if cmd == nil || !m.loading[docker.Containers] {
		t.Fatal("replacement timer did not refresh the stale section")
	}
}

func TestProgressiveImagesRemainUnknownBeforeMetadata(t *testing.T) {
	f := &progressiveBackend{fakeBackend: fakeBackend{rows: []docker.Resource{{Kind: docker.Images, Key: "demo:latest", ID: strings.Repeat("a", 64), Target: "demo:latest", Name: "demo:latest"}}}, enrichStarted: make(chan struct{}), release: make(chan struct{})}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.width, m.height = 140, 40
	m.section = docker.Images
	_, cmd := m.Update(m.refresh(docker.Images)())
	if cmd == nil || m.current().Usage.Known || strings.Contains(docker.UsageText(m.current()), "Unused") {
		t.Fatal("base image falsely reports known usage", m.current())
	}
	if len(m.rows[docker.Images]) != 0 {
		t.Fatal("base image rows published before the first-load hold expired")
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
	text := ansi.Strip(m.View().Content)
	if len(m.rows[docker.Images]) != 1 || m.current().Usage.Known || !strings.Contains(text, "loading metadata…") {
		t.Fatal("held base image rows must show the quiet pending subline", text)
	}
	if strings.Contains(text, "Unused") {
		t.Fatal("base image rows still infer usage")
	}
	close(f.release)
	m.Update(follow())
	if m.current().Summary != "enriched" {
		t.Fatal("image metadata did not publish", m.current())
	}
}

func TestEnrichmentRequiresEndpointAndCompleteResourceIdentity(t *testing.T) {
	for _, change := range []string{"endpoint", "current-id", "current-target", "result-id", "result-kind", "result-name"} {
		t.Run(change, func(t *testing.T) {
			f := &progressiveBackend{fakeBackend: fakeBackend{rows: fixtureRows()}, enrichStarted: make(chan struct{}), release: make(chan struct{})}
			m := NewModel(context.Background(), f, "local", "endpoint")
			defer m.Close()
			m.publishHold = time.Millisecond
			_, cmd := m.Update(m.refresh(docker.Containers)())
			done := make(chan tea.Msg, 1)
			go func() { done <- cmd() }()
			var msg tea.Msg
			select {
			case msg = <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("no publication decision")
			}
			_, follow := m.Update(msg)
			if follow == nil {
				t.Fatal("metadata completion lost")
			}
			switch change {
			case "endpoint":
				m.endpoint = "other"
			case "current-id":
				m.rows[0][0].ID = "replacement-full-id"
			case "current-target":
				m.rows[0][0].Target = "replacement-target"
			}
			close(f.release)
			late := follow().(enrichMsg)
			switch change {
			case "result-id":
				late.rows[0].ID = "replacement-full-id"
			case "result-kind":
				late.rows[0].Kind = docker.Images
			case "result-name":
				late.rows[0].Name = "replacement-name"
			}
			m.Update(late)
			if m.current().Summary == "enriched" {
				t.Fatal("late metadata retargeted resource", change)
			}
		})
	}
}

func TestNavigationCancelsInactiveEnrichment(t *testing.T) {
	f := &progressiveBackend{fakeBackend: fakeBackend{rows: fixtureRows()}, enrichStarted: make(chan struct{}), release: make(chan struct{})}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	_, cmd := m.Update(m.refresh(docker.Containers)())
	done := make(chan any, 1)
	go func() { done <- cmd() }()
	<-f.enrichStarted
	key(m, "3")
	select {
	case msg := <-done:
		m.Update(msg)
	case <-time.After(time.Second):
		t.Fatal("inactive metadata not cancelled")
	}
	if m.loading[docker.Containers] {
		t.Fatal("inactive section left inflight")
	}
}

func TestFreshSameSectionKeyboardPreservesRenderedCallbacks(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{rows: fixtureRows()}, "local", "endpoint")
	defer m.Close()
	m.Update(m.refresh(docker.Containers)())
	click := renderedClick(t, m.View(), "[ Actions ]")
	key(m, "1")
	m.Update(click())
	if !m.menu {
		t.Fatal("no-op section shortcut invalidated still-rendered callback")
	}
}

func TestFreshMouseSectionDoesNotReloadButToolbarForces(t *testing.T) {
	f := &invalidatingBackend{fakeBackend: fakeBackend{rows: fixtureRows()}}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.Update(m.refresh(docker.Containers)())
	m.Update(renderedClick(t, m.View(), "1  Containers")())
	if m.loading[docker.Containers] || f.lists != 1 {
		t.Fatal("fresh mouse section reloaded table")
	}
	_, cmd := m.Update(renderedClick(t, m.View(), "[ Refresh ]")())
	if cmd == nil {
		t.Fatal("toolbar did not force refresh")
	}
	m.Update(cmd())
	if strings.Join(f.events, ",") != "list,invalidate,list" {
		t.Fatal("toolbar refresh did not bypass read cache", f.events)
	}
}

func TestInitLoadsOnlyCurrentSection(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	cmd := m.Init()
	if f.lists != 0 {
		t.Fatal("Init did synchronous IO")
	}
	for s := range m.loading {
		if m.loading[s] != (docker.Section(s) == m.section) {
			t.Fatal("Init eagerly loads inactive section", s)
		}
	}
	m.Update(cmd())
	if f.lists != 1 {
		t.Fatal("Init did not load exactly the active section", f.lists)
	}
}

func TestProgressiveBaseRowsPublishAfterHoldBeforeMetadata(t *testing.T) {
	f := &progressiveBackend{fakeBackend: fakeBackend{rows: fixtureRows()}, enrichStarted: make(chan struct{}), release: make(chan struct{})}
	m := NewModel(context.Background(), f, "local", "endpoint")
	defer m.Close()
	m.publishHold = 10 * time.Millisecond
	base := m.refresh(docker.Containers)()
	_, enrich := m.Update(base)
	if f.lists != 0 || len(m.rows[docker.Containers]) != 0 || enrich == nil {
		t.Fatal("first load must hold base rows instead of publishing them", f.lists, len(m.rows[0]))
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- enrich() }()
	select {
	case <-f.enrichStarted:
	case <-time.After(time.Second):
		t.Fatal("metadata not started")
	}
	select {
	case msg := <-done:
		_, follow := m.Update(msg)
		if len(m.rows[docker.Containers]) != 2 {
			t.Fatal("held base rows not published after the hold expired", len(m.rows[0]))
		}
		if m.current().Summary == "enriched" {
			t.Fatal("metadata published before completion")
		}
		close(f.release)
		if follow == nil {
			t.Fatal("metadata completion lost")
		}
		m.Update(follow())
	case <-time.After(2 * time.Second):
		close(f.release)
		t.Fatal("publication hold never resolved")
	}
	if m.current().Summary != "enriched" {
		t.Fatal("metadata did not publish")
	}
}
