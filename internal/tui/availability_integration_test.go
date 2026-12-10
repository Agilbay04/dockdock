package tui

import (
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

// These regressions cover the two ui.go integration points owned by the UI
// writer. Keep the checks at the actual entry point, not just the predicate.
func TestAvailabilityDirectPaneEntry(t *testing.T) {
	for _, state := range []string{"exited", "created", "paused", "restarting", "dead", "unknown"} {
		t.Run(state, func(t *testing.T) {
			m := uxModel()
			m.rows[docker.Containers][0].State = state
			if cmd := m.openPane("stats"); cmd != nil || m.pane.mode != "" {
				t.Fatal("direct openPane bypassed centralized lifecycle policy")
			}
			if cmd := m.openPane("logs"); cmd == nil || m.pane.mode != "logs" {
				t.Fatal("historical logs incorrectly blocked")
			}
		})
	}
	t.Run("captured stale pane", func(t *testing.T) {
		m := uxModel()
		m.rows[m.section][0].State = "running"
		r := m.current()
		m.pane = paneState{mode: "stats", resource: r}
		m.rows[m.section][0].State = "exited"
		if cmd := m.openPane("stats"); cmd != nil {
			t.Fatal("pane refresh used stale captured state")
		}
	})
}

func TestAvailabilityCompactFooterUsesPolicy(t *testing.T) {
	m := uxModel()
	m.width = 70
	m.height = 20
	m.rows[docker.Containers][0].State = "running"
	text := ansi.Strip(m.View().Content)
	if strings.Contains(text, "s start") {
		t.Fatal("compact footer advertises invalid start")
	}
	if !strings.Contains(text, "S stop") {
		t.Fatal("compact footer lost valid stop")
	}
}
