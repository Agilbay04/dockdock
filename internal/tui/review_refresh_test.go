package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"dockdock/internal/docker"
)

type invalidatingRemoteBackend struct {
	*remoteComposeBackend
	invalidations int
}

func (b *invalidatingRemoteBackend) InvalidateReadCache() { b.invalidations++ }

type delayedRemoteBackend struct {
	*invalidatingRemoteBackend
	started chan struct{}
	release chan struct{}
}

func (b *delayedRemoteBackend) RemoteComposeVerb(context.Context, docker.ComposeProject, string) (string, error) {
	close(b.started)
	<-b.release // Deliberately ignores cancellation: the server may already be changing.
	return "late completion", nil
}
func TestCancelledRemoteComposeReconcilesAgainAfterLateCompletion(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		t.Run(map[bool]string{false: "keyboard", true: "mouse"}[mouse], func(t *testing.T) {
			base, r := remoteComposeFixture()
			b := &delayedRemoteBackend{invalidatingRemoteBackend: &invalidatingRemoteBackend{remoteComposeBackend: base}, started: make(chan struct{}), release: make(chan struct{})}
			m := NewModel(context.Background(), b, "lab", "old")
			defer m.Close()
			m.section = docker.Compose
			m.completedAt[docker.Compose] = time.Now()
			m.rows[docker.Compose] = []docker.Resource{r}
			m.selected[docker.Compose] = r.Key
			key(m, "u")
			key(m, "tab")
			cmd := key(m, "enter")
			if cmd == nil {
				t.Fatal("dashboard Up did not schedule the approved server action")
			}
			done := make(chan tea.Msg, 1)
			go func() { done <- cmd() }()
			<-b.started
			var refresh tea.Cmd
			if mouse {
				refresh = m.remoteComposeClick(hitRegion{id: "remote-cancel", token: m.modalID})
			} else {
				refresh = key(m, "esc")
			}
			if refresh == nil || b.invalidations == 0 || !m.completedAt[docker.Compose].IsZero() {
				close(b.release)
				<-done
				t.Fatal("cancel did not invalidate and reconcile uncertain server state")
			}
			if m.remote != nil || !strings.Contains(m.status, "uncertain") {
				close(b.release)
				<-done
				t.Fatal("cancel must close review without claiming rollback")
			}
			m.Update(refresh()) // A read before the server finishes cannot be final authority.
			before := b.invalidations
			close(b.release)
			late := <-done
			_, refresh = m.Update(late)
			if refresh == nil || b.invalidations <= before || !m.completedAt[docker.Compose].IsZero() {
				t.Fatal("late remote completion left a pre-completion snapshot trusted")
			}
			if m.remote != nil || m.pane.mode != "" {
				t.Fatal("late completion reopened cancelled UI")
			}
			m.Update(refresh())
			before = b.invalidations
			_, duplicate := m.Update(late)
			if duplicate != nil || b.invalidations != before {
				t.Fatal("duplicate remote completion reconciled twice")
			}
		})
	}
}

func TestLateCancelledRemoteCompletionCannotRefreshDifferentEndpoint(t *testing.T) {
	base, r := remoteComposeFixture()
	b := &invalidatingRemoteBackend{remoteComposeBackend: base}
	m := NewModel(context.Background(), b, "lab", "old")
	defer m.Close()
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{r}
	m.remote = &remoteComposeState{project: *r.Project, resource: r, connection: b.ActiveConnection(), mode: "verb", verb: "up"}
	cmd := m.remoteComposeSubmit()
	late := cmd()
	key(m, "esc")
	m.endpoint = "different"
	m.loading[docker.Compose] = false
	m.completedAt[docker.Compose] = time.Now()
	before := b.invalidations
	_, refresh := m.Update(late)
	if refresh != nil || b.invalidations != before || m.completedAt[docker.Compose].IsZero() {
		t.Fatal("old remote completion affected new endpoint")
	}
}

func TestSourceSaveQueuesAuthoritativeListBehindOldRead(t *testing.T) {
	for _, create := range []bool{false, true} {
		t.Run(map[bool]string{false: "save", true: "create"}[create], func(t *testing.T) {
			p := docker.ComposeProject{Name: "new-project", Endpoint: "endpoint", Directory: "/fixture", Files: []string{"/fixture/compose.yaml"}, Registered: true}
			authoritative := docker.Resource{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p, State: "authoritative"}
			f := &invalidatingBackend{}
			m := NewModel(context.Background(), f, "local", "endpoint")
			defer m.Close()
			m.section = docker.Compose
			m.loaded[docker.Compose] = true
			m.completedAt[docker.Compose] = time.Now()
			// Hold the pre-save result until after publication.
			old := m.refresh(docker.Compose)()
			m.source = &composeEditor{project: p, doc: &docker.ComposeDocument{Project: p, New: create}, saving: true, text: "edited"}
			_, cmd := m.Update(sourceMsg{generation: m.sourceGeneration, save: true, doc: &docker.ComposeDocument{Project: p, Text: "edited"}})
			if cmd != nil || !m.refreshAfter[docker.Compose] || len(f.events) < 2 || f.events[1] != "invalidate" || !m.completedAt[docker.Compose].IsZero() {
				t.Fatal("source Save did not queue invalidating authoritative refresh", f.events)
			}
			if len(m.rows[docker.Compose]) != 0 {
				t.Fatal("Create appended synthetic row before authoritative discovery")
			}
			f.rows = []docker.Resource{authoritative}
			_, cmd = m.Update(old)
			if cmd == nil {
				t.Fatal("old list discarded saved registration without reconciliation")
			}
			m.Update(cmd())
			if len(m.rows[docker.Compose]) != 1 || m.rows[docker.Compose][0].State != "authoritative" {
				t.Fatal("saved source not reconciled from backend")
			}
			if len(f.actions) != 0 || m.source.dirty() || m.source.err != "" {
				t.Fatal("Save changed lifecycle/editor behavior")
			}
		})
	}
}

func TestFreshRevisitsKeepSinglePendingPoll(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	_, timer := m.Update(m.refresh(docker.Containers)())
	if timer == nil {
		t.Fatal("completion did not schedule poll")
	}
	generation := m.pollGeneration
	for i := 0; i < 100; i++ {
		if cmd := key(m, "1"); cmd != nil {
			t.Fatal("fresh revisit accumulated another timer")
		}
		if m.pollGeneration != generation {
			t.Fatal("fresh revisit invalidated existing timer")
		}
	}
	m.completedAt[docker.Containers] = time.Now().Add(-time.Minute)
	_, cmd := m.Update(tickMsg{endpoint: m.endpoint, generation: generation})
	if cmd == nil || !m.loading[docker.Containers] {
		t.Fatal("deduplicated timer lost polling")
	}
}

func TestCancelledPollDuringModalLoadWaitsForCompletion(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	s := docker.Containers
	m.refresh(s)
	_, timer := m.Update(refreshMsg{endpoint: m.endpoint, section: s, generation: m.generation[s], err: context.DeadlineExceeded})
	m.pane.mode = "output"
	m.refresh(s) // Cancels the long retry timer while an explicit read is active.
	_, next := m.Update(timer())
	if next != nil {
		t.Fatal("cancelled timer rescheduled old error cadence during in-flight modal refresh")
	}
	_, next = m.Update(refreshMsg{endpoint: m.endpoint, section: s, generation: m.generation[s]})
	if next == nil {
		t.Fatal("successful modal load did not resume polling")
	}
}

func TestFreshSectionChangeRearmsSinglePollWithoutWaitingOldDeadline(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	m.SetRefreshInterval(time.Hour)
	_, timer := m.Update(m.refresh(docker.Containers)())
	m.loaded[docker.Images] = true
	m.completedAt[docker.Images] = time.Now()
	if key(m, "3") != nil || m.loading[docker.Images] {
		t.Fatal("fresh section switch started duplicate work")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- timer() }()
	select {
	case msg := <-done:
		_, next := m.Update(msg)
		if next == nil {
			t.Fatal("fresh target lost polling after timer handoff")
		}
	case <-time.After(100 * time.Millisecond):
		m.Close()
		<-done
		t.Fatal("fresh section switch left previous section timer sleeping")
	}
}

func TestPollDeadlineIsRelativeToCompletionNotCommandStart(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	m.SetRefreshInterval(200 * time.Millisecond)
	_, timer := m.Update(m.refresh(docker.Containers)())
	// Bubble Tea may not start a queued command immediately. Its delay must
	// still expire relative to the completed load, not its eventual execution.
	time.Sleep(250 * time.Millisecond)
	done := make(chan tea.Msg, 1)
	go func() { done <- timer() }()
	select {
	case msg := <-done:
		_, cmd := m.Update(msg)
		if cmd == nil || !m.loading[docker.Containers] {
			t.Fatal("expired completion deadline did not refresh")
		}
	case <-time.After(100 * time.Millisecond):
		m.Close()
		<-done
		t.Fatal("poll interval restarted when queued command began")
	}
}

func TestErrorPollingBackoffProgressionCapResetAndManual(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	s := docker.Containers
	// Backoff starts at twice the normal interval and is capped at one minute.
	for i, delay := range []time.Duration{6 * time.Second, 12 * time.Second, 24 * time.Second, 48 * time.Second, time.Minute, time.Minute, time.Minute} {
		m.refresh(s)
		_, timer := m.Update(refreshMsg{endpoint: m.endpoint, section: s, generation: m.generation[s], err: context.DeadlineExceeded})
		if timer == nil {
			t.Fatal("failed load lost polling", i)
		}
		m.completedAt[s] = time.Now().Add(-delay + time.Second)
		m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
		if m.loading[s] {
			t.Fatalf("retry %d ignored completion-relative %s backoff", i+1, delay)
		}
		m.completedAt[s] = time.Now().Add(-delay - time.Second)
		m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
		if !m.loading[s] {
			t.Fatalf("retry %d exceeded bounded %s delay", i+1, delay)
		}
	}
	// Explicit refresh bypasses the outstanding backoff immediately.
	m.Update(refreshMsg{endpoint: m.endpoint, section: s, generation: m.generation[s], err: context.DeadlineExceeded})
	if cmd := key(m, "r"); cmd == nil || !m.loading[s] {
		t.Fatal("manual refresh waited for backoff")
	}
	// A successful load resets the error streak to the ordinary cadence.
	m.Update(refreshMsg{endpoint: m.endpoint, section: s, generation: m.generation[s]})
	m.completedAt[s] = time.Now().Add(-4 * time.Second)
	m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration})
	if !m.loading[s] {
		t.Fatal("successful load did not reset backoff")
	}
}

func TestManualOnlyErrorsNeverScheduleRetries(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "endpoint")
	defer m.Close()
	m.SetRefreshInterval(0)
	for i := 0; i < 8; i++ {
		m.refresh(docker.Containers)
		_, cmd := m.Update(refreshMsg{endpoint: m.endpoint, section: docker.Containers, generation: m.generation[docker.Containers], err: context.DeadlineExceeded})
		if cmd != nil {
			t.Fatal("manual-only error scheduled polling")
		}
	}
	if key(m, "r") == nil {
		t.Fatal("manual refresh disabled after failures")
	}
}

func TestFailedRemoteComposeReconcilesWithoutLosingError(t *testing.T) {
	for _, failure := range []error{context.DeadlineExceeded, context.Canceled} {
		t.Run(failure.Error(), func(t *testing.T) {
			base, r := remoteComposeFixture()
			base.err = failure
			b := &invalidatingRemoteBackend{remoteComposeBackend: base}
			m := NewModel(context.Background(), b, "lab", "old")
			defer m.Close()
			m.section = docker.Compose
			m.rows[docker.Compose] = []docker.Resource{r}
			m.completedAt[docker.Compose] = time.Now()
			m.remote = &remoteComposeState{project: *r.Project, resource: r, connection: b.ActiveConnection(), mode: "verb", verb: "up"}
			cmd := m.remoteComposeSubmit()
			if cmd == nil {
				t.Fatal("remote submit not dispatched")
			}
			_, refresh := m.Update(cmd())
			if b.invalidations == 0 || refresh == nil || !m.completedAt[docker.Compose].IsZero() {
				t.Fatal("failed remote mutation retained trusted freshness or omitted reconciliation", b.invalidations)
			}
			if m.remote == nil || m.remote.loading || m.remote.err == "" {
				t.Fatal("error dialog lost")
			}
		})
	}
}
