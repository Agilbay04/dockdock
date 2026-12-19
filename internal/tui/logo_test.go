package tui

import (
	"dockdock/internal/buildinfo"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestHelpAboutPointerScrollableAtMinimumSize(t *testing.T) {
	m := uxModel()
	defer m.Close()
	m.width, m.height = 76, 22
	if strings.Contains(ansi.Strip(m.View().Content), "####++") {
		t.Fatal("logo permanently occupies dashboard")
	}
	key(m, "?")
	if strings.Contains(m.pane.content, buildinfo.Logo) || !strings.Contains(m.pane.content, "dockdock v1.4.0") || !strings.Contains(m.pane.content, "dockdock --about") {
		t.Fatal("help must use a short version/About pointer, not the full ASCII logo")
	}
	first := ansi.Strip(m.View().Content)
	for _, want := range []string{"CONTAINERS ACTIONS", "start", "logs", "All Actions", "Close"} {
		if !strings.Contains(first, want) {
			t.Fatalf("first page commands missing %q: %s", want, first)
		}
	}
	seenAbout := false
	for i := 0; i <= len(m.paneLines()); i++ {
		view := m.View()
		text := ansi.Strip(view.Content)
		if strings.Contains(text, "dockdock --about") {
			seenAbout = true
		}
		if !strings.Contains(text, "Close") {
			t.Fatal("close unavailable while scrolling")
		}
		lines := strings.Split(text, "\n")
		if len(lines) > 22 {
			t.Fatalf("help exceeds height: %d", len(lines))
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > 76 {
				t.Fatalf("help exceeds width: %q", line)
			}
		}
		key(m, "down")
	}
	if !seenAbout {
		t.Fatal("about pointer unreachable")
	}
	key(m, "end")
	if !strings.Contains(ansi.Strip(m.View().Content), "Force-removing resources is disabled") {
		t.Fatal("safety no longer reachable")
	}
	key(m, "home")
	if m.pane.offset != 0 || !strings.Contains(ansi.Strip(m.View().Content), "CONTAINERS ACTIONS") {
		t.Fatal("home did not return to commands")
	}
	m.Update(renderedClick(t, m.View(), "[ Close ]")())
	if m.pane.mode != "" {
		t.Fatal("help close failed")
	}
}
