package tui

import (
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestLazyPanesScrollAndStaleResponse(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.Update(m.refresh(docker.Containers)())
	cmd := key(m, "l")
	if cmd == nil || f.views != 0 {
		t.Fatal("logs not lazy asynchronous")
	}
	reply := cmd()
	m.Update(reply)
	if m.pane.mode != "logs" || f.views != 1 {
		t.Fatal("logs pane")
	}
	m.pane.content = strings.Repeat("fixture log line\n", 40)
	key(m, "j")
	if m.pane.offset != 1 {
		t.Fatal("cannot scroll")
	}
	key(m, "esc")
	m.Update(reply)
	if m.pane.mode != "" {
		t.Fatal("stale view reopened")
	}
	m.rows[docker.Containers][0].State = "running"
	cmd = key(m, "t")
	m.Update(cmd())
	if m.pane.mode != "stats" {
		t.Fatal("stats")
	}
	key(m, "esc")
	cmd = key(m, "enter")
	m.Update(cmd())
	if m.pane.mode != "detail" {
		t.Fatal("detail")
	}
	key(m, "esc")
	key(m, "?")
	if m.pane.mode != "help" {
		t.Fatal("help")
	}
}

func TestNarrowUnicodeAndTerminalSafeView(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	f.rows[0].Name = "demo-红🙂\x1b]52;c;bad\a\u202e"
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.Update(m.refresh(docker.Containers)())
	for _, size := range [][2]int{{1, 1}, {18, 6}, {40, 12}, {80, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		v := m.View()
		if !v.AltScreen {
			t.Fatal("not full screen")
		}
		lines := strings.Split(v.Content, "\n")
		if len(lines) > size[1] {
			t.Fatalf("too tall %v: %d", size, len(lines))
		}
		for _, line := range lines {
			if lipgloss.Width(line) > size[0] {
				t.Fatalf("too wide %v: %q", size, line)
			}
		}
		if strings.Contains(v.Content, "52;c;") || strings.Contains(v.Content, "\u202e") {
			t.Fatal("terminal injection")
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(m.View().Content, "红🙂") {
		t.Fatal("Unicode lost")
	}
	m.Update(tea.WindowSizeMsg{Width: 18, Height: 6})
	key(m, "s")
	if m.pending != nil {
		t.Fatal("mutation allowed with hidden prompt")
	}
}
