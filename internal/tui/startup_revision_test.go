package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dockdock/internal/docker"
)

type launchPolicyBackend struct {
	*connectionBackend
	offer bool
}

func (b *launchPolicyBackend) ShouldOfferLastConnection() bool { return b.offer }

func TestStartupProbeHonorsExplicitLaunchPolicy(t *testing.T) {
	b := &launchPolicyBackend{connectionBackend: lastServerFixture()}
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	if cmd := m.lastServerProbe(); cmd != nil {
		t.Fatal("explicit default launch probed remembered server")
	}
	b.offer = true
	cmd := m.lastServerProbe()
	if cmd == nil {
		t.Fatal("implicit default launch lost probe")
	}
	m.Update(cmd())
	if m.startup == nil {
		t.Fatal("implicit default launch lost offer")
	}
}

func TestStartupProbeCannotReopenAfterSessionSwitch(t *testing.T) {
	b := lastServerFixture()
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	probe := m.lastServerProbe()
	result := probe() // queued before the switch
	oldGeneration := m.startupGeneration
	next := docker.Docker{Exec: &recordingRunner{}, Endpoint: docker.Endpoint{Host: "unix:///example.test/new.sock"}}
	m.applyConnection(connectionResultMsg{next: next})
	m.Update(result)
	if m.startup != nil {
		t.Fatal("queued old Local probe reopened after manual Connect")
	}
	if m.startupGeneration <= oldGeneration {
		t.Fatal("session switch did not invalidate startup generation")
	}
}

func TestStartupProbeRechecksActualEndpointAndRemoteModal(t *testing.T) {
	for _, action := range []string{"endpoint", "remote"} {
		t.Run(action, func(t *testing.T) {
			b := lastServerFixture()
			m := NewModel(context.Background(), b, "default", "local-id")
			defer m.Close()
			result := m.lastServerProbe()()
			if action == "endpoint" {
				b.active.Identity = "changed"
			} else {
				m.remote = &remoteComposeState{}
			}
			m.Update(result)
			if m.startup != nil {
				t.Fatal("probe ignored actual endpoint or remote modal")
			}
		})
	}
}

// The real result callback must not perform persistence on the UI goroutine.
func TestConnectionHistoryIsAsyncAndReportsFailure(t *testing.T) {
	b := &failingMemoryBackend{connectionBackend: lastServerFixture()}
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	m.connections = &connectionsState{loading: true}
	next := docker.Docker{Exec: &recordingRunner{}, Endpoint: docker.Endpoint{Host: "unix:///example.test/new.sock"}}
	_, cmd := m.Update(connectionResultMsg{kind: "connect", generation: m.connectionGeneration, next: next})
	if b.writes != 0 {
		t.Fatal("connection result persisted synchronously on UI goroutine")
	}
	if cmd == nil {
		t.Fatal("no asynchronous persistence command")
	}
	driveHistoryCommands(m, cmd)
	if b.writes != 1 {
		t.Fatal("successful Connect did not persist", b.writes)
	}
	if !strings.Contains(m.status, "Could not update remembered connection") || strings.Contains(m.status, "private-secret") {
		t.Fatal("missing generic visible persistence warning", m.status)
	}
}

type failingMemoryBackend struct {
	*connectionBackend
	writes int
}

func (b *failingMemoryBackend) RememberConnection(context.Context, docker.Connection) error {
	b.writes++
	return errors.New("private-secret")
}
func (b *failingMemoryBackend) ForgetLastConnection(context.Context) error {
	b.writes++
	return errors.New("private-secret")
}
func driveHistoryCommands(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		// Exercise refresh/history only: host sampling has its own injected fixtures.
		// Never invoke the real local/SSH metrics capability in history tests.
		for _, c := range batch[:min(2, len(batch))] {
			driveHistoryCommands(m, c)
		}
		return
	}
	m.Update(msg)
}
func TestStartupProbeCannotReopenAfterManualConnections(t *testing.T) {
	b := lastServerFixture()
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	result := m.lastServerProbe()()
	cmd := m.openConnections()
	if cmd == nil {
		t.Fatal("cannot open Connections")
	}
	m.Update(cmd())
	m.closeConnections()
	m.Update(result)
	if m.startup != nil {
		t.Fatal("startup probe reopened after manual Connections")
	}
}

func TestConnectionHistoryForgetIsAsyncAndStaleResultsDoNotWarn(t *testing.T) {
	b := &failingMemoryBackend{connectionBackend: lastServerFixture()}
	b.last.Identity = "changed"
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	_, cmd := m.Update(m.lastServerProbe()())
	if b.writes != 0 {
		t.Fatal("stale history clear blocked Update")
	}
	if cmd == nil {
		t.Fatal("stale history clear not scheduled")
	}
	result := cmd()
	m.memoryGeneration++
	m.status = "new session"
	m.Update(result)
	if m.status != "new session" {
		t.Fatal("old persistence result changed new session")
	}
}

type pausedDiskMemory struct {
	*connectionBackend
	disk             docker.Docker
	entered, release chan struct{}
}

func (b *pausedDiskMemory) RememberConnection(_ context.Context, c docker.Connection) error {
	close(b.entered)
	<-b.release
	// Simulate an older publish already beyond cancellation; ordering must still
	// prevent it from overwriting a newer clear/save.
	return b.disk.RememberConnection(context.Background(), c)
}

type historyEndpointRunner struct{}

func (historyEndpointRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	if len(args) >= 2 && args[0] == "context" && args[1] == "show" {
		return []byte("default\n"), nil
	}
	if len(args) >= 2 && args[0] == "context" && args[1] == "ls" {
		return []byte(`{"Name":"default","Current":true,"DockerEndpoint":"unix:///example.test/docker.sock"}
{"Name":"server-a","Current":false,"DockerEndpoint":"ssh://server-a.example.test"}`), nil
	}
	if len(args) >= 3 && args[0] == "context" && args[1] == "inspect" {
		host := "ssh://" + args[2] + ".example.test"
		if args[2] == "default" {
			host = "unix:///example.test/docker.sock"
		}
		return []byte(fmt.Sprintf(`[{"Name":%q,"Endpoints":{"docker":{"Host":%q}}}]`, args[2], host)), nil
	}
	return nil, nil
}
func historyNext(t *testing.T, name, path string) docker.Docker {
	t.Helper()
	exec := historyEndpointRunner{}
	ep, err := docker.ResolveEndpoint(context.Background(), exec, name, nil)
	if err != nil {
		t.Fatal(err)
	}
	return docker.Docker{Exec: exec, Endpoint: ep, Store: &docker.Registry{Path: path}}
}
func historyOnly(t *testing.T, cmd tea.Cmd) tea.Cmd {
	t.Helper()
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 3 {
		t.Fatal("missing refresh/history batch")
	}
	return batch[1]
}
func TestHistoryOlderPausedWriteCannotResurrectAfterNewerConnect(t *testing.T) {
	for _, newest := range []string{"default", "server-b"} {
		t.Run(newest, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "private")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "projects.json")
			disk := historyNext(t, "server-a", path)
			b := &pausedDiskMemory{connectionBackend: lastServerFixture(), disk: disk, entered: make(chan struct{}), release: make(chan struct{})}
			m := NewModel(context.Background(), b, "default", "local-id")
			defer m.Close()
			old := historyOnly(t, m.applyConnection(connectionResultMsg{next: disk}))
			oldDone := make(chan tea.Msg, 1)
			go func() { oldDone <- old() }()
			select {
			case <-b.entered:
			case <-time.After(3 * time.Second):
				t.Fatal("older write did not start")
			}
			next := historyNext(t, newest, path)
			newer := historyOnly(t, m.applyConnection(connectionResultMsg{next: next}))
			newerDone := make(chan tea.Msg, 1)
			go func() { newerDone <- newer() }()
			// Newer work must not publish ahead of the in-flight old write.
			select {
			case <-newerDone:
				t.Fatal("newer write bypassed older publication")
			case <-time.After(25 * time.Millisecond):
			}
			close(b.release)
			select {
			case msg := <-oldDone:
				m.Update(msg)
			case <-time.After(3 * time.Second):
				t.Fatal("older write stuck")
			}
			select {
			case msg := <-newerDone:
				m.Update(msg)
			case <-time.After(3 * time.Second):
				t.Fatal("newer write stuck")
			}
			got, ok := next.LastConnection()
			if newest == "default" {
				if ok {
					t.Fatal("late old write resurrected cleared history", got)
				}
			} else if !ok || got.Name != "server-b" || got.Identity != next.ActiveConnection().Identity {
				t.Fatal("history not newest successful connection", got, ok)
			}
		})
	}
}
func TestStartupYesThenConnectionsDefaultUsesRealControllerCallbacks(t *testing.T) {
	for _, size := range [][2]int{{76, 22}, {80, 24}, {76, 25}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "private")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			runner := historyEndpointRunner{}
			ep, err := docker.ResolveEndpoint(context.Background(), runner, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			d := docker.Docker{Exec: runner, Endpoint: ep, Store: &docker.Registry{Path: filepath.Join(dir, "projects.json")}}
			ssh := historyNext(t, "server-a", d.Store.Path).ActiveConnection()
			if err = d.RememberConnection(context.Background(), ssh); err != nil {
				t.Fatal(err)
			}
			m := NewModel(context.Background(), d, d.Endpoint.Banner(), d.Endpoint.Identity())
			defer m.Close()
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			batch := m.Init()().(tea.BatchMsg)
			m.Update(batch[0]())
			m.Update(batch[1]()) // startup probe; polling starts only after list completion
			if m.startup == nil || m.startup.yes {
				t.Fatal("missing default-No offer")
			}
			// Real rendered mouse Yes callback, not a manufactured result.
			_, connect := m.Update(renderedClick(t, m.View(), "[ Yes ]")())
			if connect == nil {
				t.Fatal("Yes did not schedule connect")
			}
			_, after := m.Update(connect())
			driveHistoryCommands(m, after)
			active := m.backend.(docker.Docker).ActiveConnection()
			if active.Name != "server-a" || active.Kind != "SSH" {
				t.Fatal("Yes did not install remote backend", active)
			}
			if last, ok := d.LastConnection(); !ok || last.Name != "server-a" {
				t.Fatal("successful startup not remembered", last, ok)
			}
			list := m.openConnections()
			if list == nil {
				t.Fatal("Connections unavailable")
			}
			m.Update(list())
			key(m, "home")
			if m.connections.rows[m.connections.selected].Name != "default" {
				t.Fatal("default not selected")
			}
			_, connect = m.Update(renderedClick(t, m.View(), "[ Connect ]")())
			if connect == nil {
				t.Fatal("default Connect absent")
			}
			_, after = m.Update(connect())
			driveHistoryCommands(m, after)
			active = m.backend.(docker.Docker).ActiveConnection()
			if active.Name != "default" || active.Kind != "Local" || m.endpoint != active.Identity {
				t.Fatal("default Connect did not replace current backend", active, m.endpoint)
			}
			if last, ok := d.LastConnection(); ok {
				t.Fatal("Local Connect did not clear history", last)
			}
		})
	}
}
func TestHistoryCanceledWaitDoesNotWaitForOlderIO(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	disk := historyNext(t, "server-a", filepath.Join(dir, "projects.json"))
	b := &pausedDiskMemory{connectionBackend: lastServerFixture(), disk: disk, entered: make(chan struct{}), release: make(chan struct{})}
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	old := historyOnly(t, m.applyConnection(connectionResultMsg{next: disk}))
	done := make(chan tea.Msg, 1)
	go func() { done <- old() }()
	<-b.entered
	defer func() { close(b.release); <-done }()
	newer := m.rememberActive(docker.Connection{Name: "default", Kind: "Local", Identity: m.endpoint})
	m.memoryCancel()
	wait := make(chan tea.Msg, 1)
	go func() { wait <- newer() }()
	select {
	case <-wait:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("canceled persistence waiter blocked behind older IO")
	}
}
func TestStartupProbeRechecksModelEndpoint(t *testing.T) {
	b := lastServerFixture()
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	result := m.lastServerProbe()()
	m.endpoint = "new-model-endpoint"
	m.Update(result)
	if m.startup != nil {
		t.Fatal("startup probe ignored model endpoint identity")
	}
}

func TestStartupConnectCanceledOrClosedCannotApplyLateResult(t *testing.T) {
	for _, action := range []string{"cancel", "close"} {
		t.Run(action, func(t *testing.T) {
			b := lastServerFixture()
			m := NewModel(context.Background(), b, "default", "local-id")
			defer m.Close()
			m.Update(m.lastServerProbe()())
			key(m, "tab")
			connect := key(m, "enter")
			if connect == nil {
				t.Fatal("missing startup connect")
			}
			result := connect()
			if action == "close" {
				m.Close()
			} else {
				key(m, "esc")
			}
			m.Update(result)
			if m.backend != b || m.endpoint != "local-id" || len(b.remembered) != 0 {
				t.Fatal("late startup Connect replaced canceled/closed session")
			}
		})
	}
}
func TestStartupProbeDoesNotClearHistoryBehindRemoteModal(t *testing.T) {
	b := lastServerFixture()
	b.last.Identity = "old"
	m := NewModel(context.Background(), b, "default", "local-id")
	defer m.Close()
	result := m.lastServerProbe()()
	m.remote = &remoteComposeState{}
	_, cmd := m.Update(result)
	if cmd != nil {
		t.Fatal("stale startup probe scheduled history clear behind remote modal")
	}
}
