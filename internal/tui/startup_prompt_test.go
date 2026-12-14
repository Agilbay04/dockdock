package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

var errTestUnreachable = errors.New("unreachable")

// initCmds drives the real Init batch (its long-running tick simply misses the
// test's collection window).
func initCmds(m *Model, msgs chan<- tea.Msg) {
	msg := m.Init()()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		msgs <- msg
		return
	}
	for _, c := range batch {
		if c != nil {
			go func(c tea.Cmd) { msgs <- c() }(c)
		}
	}
}

func lastServerFixture() *connectionBackend {
	b := connectionFixture()
	b.active = docker.Connection{Name: "default", Kind: "Local", Address: "unix:///var/run/docker.sock", Identity: "local-id"}
	b.last = docker.LastConnection{Name: "demo", Identity: "demo-id"}
	b.lastOK = true
	b.next = docker.Docker{Exec: &recordingRunner{}, Endpoint: docker.Endpoint{Host: "ssh://demo.example"}}
	return b
}

// Model start remembers the last server and asks explicitly; the default
// answer is No (Enter stays Local) and never auto-connects.
func TestStartupPromptRemembersLastServerDefaultNo(t *testing.T) {
	b := lastServerFixture()
	m := NewModel(context.Background(), b, "default", "local-id")
	msgs := make(chan tea.Msg, 8)
	initCmds(m, msgs)
	deadline := time.After(3 * time.Second)
	sawPrompt := false
	for !sawPrompt {
		select {
		case msg := <-msgs:
			m.Update(msg)
			if _, ok := msg.(startupMsg); ok {
				sawPrompt = true
			}
		case <-deadline:
			t.Fatal("no startup prompt at Model start")
		}
	}
	if m.startup == nil || m.startup.candidate.Name != "demo" {
		t.Fatal("startup dialog missing", m.startup)
	}
	text := ansi.Strip(m.View().Content)
	for _, s := range []string{"Last session: demo (SSH)", "Connect now?", "[ Yes ]", "[ No ]"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing startup dialog text", s, text)
		}
	}
	if renderedClick(t, m.View(), "[ Yes ]") == nil || renderedClick(t, m.View(), "[ No ]") == nil {
		t.Fatal("startup buttons not mouse-reachable")
	}
	// Default focus is No: Enter stays Local without connecting.
	key(m, "enter")
	if m.startup != nil || m.endpoint != "local-id" || m.backend != b {
		t.Fatal("Enter did not stay Local", m.startup, m.endpoint)
	}
	for _, c := range b.calls {
		if c == "connect" {
			t.Fatal("default answer connected")
		}
	}
	// Mouse [ No ] closes without connecting either.
	m.Update(startupMsg{endpoint: "local-id", generation: m.startupGeneration, candidate: b.connections[0], ok: true})
	m.Update(renderedClick(t, m.View(), "[ No ]")())
	if m.startup != nil {
		t.Fatal("mouse No kept the dialog")
	}
	for _, c := range b.calls {
		if c == "connect" {
			t.Fatal("mouse No connected")
		}
	}
}

func TestStartupPromptYesConnectsAndEscIsNo(t *testing.T) {
	for _, answer := range []string{"yes", "esc"} {
		b := lastServerFixture()
		m := NewModel(context.Background(), b, "default", "local-id")
		m.startupGeneration = 1
		m.Update(startupMsg{endpoint: "local-id", generation: 1, candidate: b.connections[0], ok: true})
		if m.startup == nil {
			t.Fatal("prompt not shown")
		}
		b.calls = nil
		if answer == "yes" {
			key(m, "tab")
			cmd := key(m, "enter")
			if cmd == nil {
				t.Fatal("Yes did not schedule connect")
			}
			for _, c := range b.calls {
				if c == "connect" {
					t.Fatal("synchronous connect")
				}
			}
			_, refresh := m.Update(cmd())
			if refresh == nil || m.endpoint == "local-id" || m.startup != nil {
				t.Fatal("Yes did not connect", m.endpoint, m.startup)
			}
			driveHistoryCommands(m, refresh)
			if len(b.remembered) != 1 {
				t.Fatal("successful connect not remembered", b.remembered)
			}
		} else {
			key(m, "esc")
			if m.startup != nil || m.endpoint != "local-id" || len(b.remembered) != 0 {
				t.Fatal("Esc did not answer No")
			}
		}
	}
}

// Connect failure leaves the session Local with a generic error.
func TestStartupPromptFailureLeavesLocalWithGenericError(t *testing.T) {
	b := lastServerFixture()
	m := NewModel(context.Background(), b, "default", "local-id")
	m.startupGeneration = 1
	m.Update(startupMsg{endpoint: "local-id", generation: 1, candidate: b.connections[0], ok: true})
	key(m, "tab")
	b.err = errTestUnreachable
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("missing connect")
	}
	m.Update(cmd())
	if m.endpoint != "local-id" || m.backend != b || m.startup == nil || m.startup.err == "" {
		t.Fatal("failure changed session", m.endpoint, m.startup)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "unreachable") {
		t.Fatal("generic error hidden")
	}
	if len(b.remembered) != 0 {
		t.Fatal("failed connect remembered", b.remembered)
	}
}

// No prompt for: no state, corrupt state, missing name, changed identity
// (silently dropped), Local/default memory, and explicit different endpoints.
func TestStartupPromptNoPromptCases(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*connectionBackend, *Model)
		drop  bool
	}{
		{"no-state", func(b *connectionBackend, m *Model) { b.lastOK = false }, false},
		{"corrupt-state", func(b *connectionBackend, m *Model) {
			b.lastOK = false
			b.last = docker.LastConnection{Name: "demo", Identity: "demo-id"}
		}, false},
		{"name-missing", func(b *connectionBackend, m *Model) {
			b.last = docker.LastConnection{Name: "gone", Identity: "demo-id"}
		}, false},
		{"identity-mismatch", func(b *connectionBackend, m *Model) {
			b.last = docker.LastConnection{Name: "demo", Identity: "changed"}
		}, true},
		{"remembered-local", func(b *connectionBackend, m *Model) {
			b.last = docker.LastConnection{Name: "spare", Identity: "spare-id"}
		}, false},
		{"explicit-ssh-endpoint", func(b *connectionBackend, m *Model) { b.active.Kind = "SSH"; b.active.Name = "lab" }, false},
		{"explicit-local-endpoint", func(b *connectionBackend, m *Model) { b.active.Name = "otherlocal" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := lastServerFixture()
			m := NewModel(context.Background(), b, "default", "local-id")
			tc.setup(b, m)
			cmd := m.lastServerProbe()
			if cmd == nil {
				if m.startup != nil {
					t.Fatal("prompt without probe")
				}
				return
			}
			_, history := m.Update(cmd())
			driveHistoryCommands(m, history)
			if m.startup != nil {
				t.Fatal("unexpected prompt")
			}
			if tc.drop && b.forgot != 1 {
				t.Fatal("stale state not dropped silently", b.forgot)
			}
			if !tc.drop && b.forgot != 0 {
				t.Fatal("state dropped unexpectedly", b.forgot)
			}
		})
	}
}

// Both new dialogs (edit review and the startup prompt) fully fit at the
// minimum and normal sizes; below minimum, approval is refused but No/Esc stay
// available.
func TestConnectionsAndStartupDialogsFitMinimumSizes(t *testing.T) {
	for _, size := range [][2]int{{76, 22}, {80, 24}, {76, 25}} {
		b := connectionFixture()
		m := NewModel(context.Background(), b, "local", "old")
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.Update(physical(m, tea.KeyF2, 0)())
		m.Update(renderedClick(t, m.View(), "[ Edit ]")())
		m.Update(renderedClick(t, m.View(), "[ Review ]")())
		if !m.connectionConfirmationFits() {
			t.Fatal("review dialog does not fit", size)
		}
		text := ansi.Strip(m.View().Content)
		for _, line := range m.connectionReviewLines() {
			if !strings.Contains(text, line) {
				t.Fatal("review line clipped", line, size)
			}
		}
		for _, line := range strings.Split(text, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("width overflow", size)
			}
		}
		sb := lastServerFixture()
		sm := NewModel(context.Background(), sb, "default", "local-id")
		sm.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		sm.startupGeneration = 1
		sm.Update(startupMsg{endpoint: "local-id", generation: 1, candidate: sb.connections[0], ok: true})
		if !sm.startupPromptFits() {
			t.Fatal("startup dialog does not fit", size)
		}
		text = ansi.Strip(sm.View().Content)
		for _, line := range sm.startupPromptLines() {
			if !strings.Contains(text, line) {
				t.Fatal("startup line clipped", line, size)
			}
		}
		for _, line := range strings.Split(text, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("width overflow", size)
			}
		}
	}
	b := lastServerFixture()
	m := NewModel(context.Background(), b, "default", "local-id")
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	m.startupGeneration = 1
	m.Update(startupMsg{endpoint: "local-id", generation: 1, candidate: b.connections[0], ok: true})
	key(m, "tab")
	if cmd := key(m, "enter"); cmd != nil {
		t.Fatal("clipped startup approval executed")
	}
	key(m, "esc")
	if m.startup != nil {
		t.Fatal("Esc blocked below minimum")
	}
}

func TestStartupRememberOnlyOnSuccessfulConnect(t *testing.T) {
	b := lastServerFixture()
	m := NewModel(context.Background(), b, "default", "local-id")
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	_, cmd := m.Update(renderedClick(t, m.View(), "[ Test ]")())
	if cmd == nil {
		t.Fatal("missing test")
	}
	m.Update(cmd())
	if len(b.remembered) != 0 {
		t.Fatal("Test wrote last-server memory", b.remembered)
	}
	b.err = errTestUnreachable
	_, cmd = m.Update(renderedClick(t, m.View(), "[ Connect ]")())
	if cmd == nil {
		t.Fatal("missing connect")
	}
	m.Update(cmd())
	if len(b.remembered) != 0 {
		t.Fatal("failed Connect wrote last-server memory", b.remembered)
	}
	b.err = nil
	// Successful Connect to Local clears/updates the memory to Local.
	b.next = docker.Docker{Exec: &recordingRunner{}, Endpoint: docker.Endpoint{Host: "unix:///demo.sock"}}
	_, cmd = m.Update(renderedClick(t, m.View(), "[ Connect ]")())
	if cmd == nil {
		t.Fatal("missing local connect")
	}
	_, refresh := m.Update(cmd())
	if refresh == nil {
		t.Fatal("local connect not applied")
	}
	driveHistoryCommands(m, refresh)
	if len(b.remembered) != 1 || b.remembered[0].Kind != "Local" {
		t.Fatal("Local switch not remembered/cleared", b.remembered)
	}
}
