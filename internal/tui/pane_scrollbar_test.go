package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func scrollbarModel() *Model {
	m := NewModel(context.Background(), &fakeBackend{}, "fixture", "endpoint")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.openPane("help")
	m.pane.content = strings.Repeat("row\n", 44) + "last"
	return m
}

// Coordinates are zero-based terminal cells, not byte offsets in styled output.
func scrollbarCells(t *testing.T, m *Model) string {
	t.Helper()
	pw := min(96, m.width-6)
	x := (m.width-pw)/2 + pw - 3
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")
	var cells strings.Builder
	for y := 6; y < 6+m.paneCapacity(); y++ {
		line := []rune(rows[y])
		if x >= len(line) {
			t.Fatalf("track past EOL at %d,%d", x, y)
		}
		cells.WriteRune(line[x])
	}
	return cells.String()
}

func trackClick(t *testing.T, m *Model, row int) tea.Cmd {
	t.Helper()
	pw := min(96, m.width-6)
	v := m.View()
	cmd := v.OnMouse(tea.MouseClickMsg{X: (m.width-pw)/2 + pw - 3, Y: 6 + row, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("rendered track has no click handler")
	}
	return cmd
}

func TestPaneScrollbarTrackPagesAndClamps(t *testing.T) {
	m := scrollbarModel()
	m.Update(trackClick(t, m, 8)())
	if m.pane.offset != 9 || m.pane.mode != "help" || m.pending != nil {
		t.Fatalf("track did not page down safely: %+v", m.pane)
	}
	if got := scrollbarCells(t, m); got != "┃┃█┃┃┃┃┃┃" {
		t.Fatalf("middle track %q", got)
	}
	m.Update(trackClick(t, m, 0)())
	if m.pane.offset != 0 {
		t.Fatal("track did not page up")
	}
	key(m, "end")
	if got := scrollbarCells(t, m); got != "┃┃┃┃┃┃┃┃█" {
		t.Fatalf("bottom track %q", got)
	}
	m.Update(trackClick(t, m, 8)())
	if m.pane.offset != 36 {
		t.Fatal("thumb click moved offset")
	}
	key(m, "pgup")
	if m.pane.offset != 27 {
		t.Fatal("PgUp regressed")
	}
	cmd := m.View().OnMouse(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	m.Update(cmd())
	if m.pane.offset != 26 {
		t.Fatal("wheel regressed")
	}
}

func TestPaneScrollbarRejectsStalePaneHit(t *testing.T) {
	m := scrollbarModel()
	stale := trackClick(t, m, 8)()
	m.closePane()
	m.openPane("help")
	m.pane.content = strings.Repeat("new\n", 50)
	m.Update(stale)
	if m.pane.offset != 0 {
		t.Fatal("old pane hit scrolled a replacement modal")
	}
}

func TestPaneScrollbarResizeAndShortResultsClampOffset(t *testing.T) {
	m := scrollbarModel()
	key(m, "end")
	stale := trackClick(t, m, 0)()
	m.Update(tea.WindowSizeMsg{Width: 144, Height: 42})
	if m.pane.offset != 16 {
		t.Fatalf("resize offset = %d, want 16", m.pane.offset)
	}
	m.Update(stale)
	if m.pane.offset != 16 {
		t.Fatal("stale resize hit")
	}
	m.Update(paneMsg{generation: m.pane.generation, content: "short"})
	if m.pane.offset != 0 {
		t.Fatal("short result did not clamp")
	}
	for _, content := range []string{"", "short", "a\nb\nc"} {
		m.pane.content = content
		if got := scrollbarCells(t, m); got != strings.Repeat("█", m.paneCapacity()) {
			t.Fatalf("fits/empty track %q", got)
		}
		m.Update(trackClick(t, m, m.paneCapacity()-1)())
		if m.pane.offset != 0 {
			t.Fatal("fits click scrolled")
		}
	}
}

func TestPaneScrollbarSharedModesLoadingAndRefreshSafety(t *testing.T) {
	for _, mode := range []string{"disk", "help", "detail", "logs", "stats", "output"} {
		t.Run(mode, func(t *testing.T) {
			m := scrollbarModel()
			m.pane.mode = mode
			m.Update(trackClick(t, m, 8)())
			if m.pane.offset != 9 || m.pane.mode != mode || m.pending != nil || m.pendingOp != nil || m.form != nil {
				t.Fatal("track invoked non-scroll action")
			}
			stale := trackClick(t, m, 8)()
			m.closePane()
			m.pane.mode = mode
			m.pane.loading = true
			m.Update(stale)
			if m.pane.offset != 0 {
				t.Fatal("stale hit scrolled loading modal")
			}
			if got := scrollbarCells(t, m); got != strings.Repeat("█", m.paneCapacity()) {
				t.Fatalf("loading track %q", got)
			}
			m.Update(trackClick(t, m, 8)())
			if m.pane.offset != 0 || !m.pane.loading || m.pane.mode != mode {
				t.Fatal("loading click invoked an action")
			}
			m.Update(paneMsg{generation: m.pane.generation, content: "short"})
			m.Update(trackClick(t, m, 8)())
			if m.pane.offset != 0 || m.pane.mode != mode {
				t.Fatal("short result click closed/scrolled pane")
			}
		})
	}
}

func TestPaneScrollbarProportionalThumbAfterResize(t *testing.T) {
	m := scrollbarModel()
	m.Update(tea.WindowSizeMsg{Width: 144, Height: 42})
	if got := scrollbarCells(t, m); strings.Count(got, "█") != 18 || !strings.HasPrefix(got, strings.Repeat("█", 18)) {
		t.Fatalf("proportional top %q", got)
	}
	key(m, "end")
	if got := scrollbarCells(t, m); !strings.HasSuffix(got, strings.Repeat("█", 18)) {
		t.Fatalf("proportional bottom %q", got)
	}
}

func TestPaneScrollbarTopAndReservedWrapping(t *testing.T) {
	m := scrollbarModel()
	if got := scrollbarCells(t, m); got != "█┃┃┃┃┃┃┃┃" {
		t.Fatalf("top scrollbar = %q", got)
	}
	m.pane.content = strings.Repeat("x", 130)
	for _, line := range m.paneLines() {
		if ansi.StringWidth(line) > 64 {
			t.Fatalf("content did not reserve scrollbar/gutter: width %d", ansi.StringWidth(line))
		}
	}
}
