package tui

import (
	"dockdock/internal/docker"
	"testing"
)

func TestResourceSelectionMovementClearsBothOldLines(t *testing.T) {
	for _, section := range []docker.Section{docker.Containers, docker.Images} {
		m := uxModel()
		m.section = section
		m.rows[section] = []docker.Resource{
			{Kind: section, Key: "first", ID: "first-id", Name: "demo-界1️⃣-café", Target: "first", State: "running"},
			{Kind: section, Key: "second", ID: "second-id", Name: "second-👩‍💻", Target: "second", State: "exited"},
		}
		key(m, "down")
		if m.current().Key != "second" {
			t.Fatal("selection did not move")
		}
		grid := renderedCellGrid(m.View().Content)
		tableW := m.width - 21 - min(52, 32+max(0, m.width-112)/3) - 1
		for y := 12; y < 16; y++ {
			for x := 21; x < 20+tableW-1; x++ {
				want := slate.GetBackground()
				if y >= 14 {
					want = selectedStyle.GetBackground()
				}
				if !equalRenderedColor(grid[y][x].Style.Bg, want) {
					t.Fatalf("%s moved selection has wrong background (%d,%d)", section, x, y)
				}
			}
		}
	}
}

func TestSelectedContainerPreservesSemanticStatusColor(t *testing.T) {
	for _, state := range []string{"running", "paused", "restarting", "exited", "created", "dead", "unknown", ""} {
		m := uxModel()
		r := m.rows[docker.Containers][0]
		r.State = state
		m.rows[docker.Containers] = []docker.Resource{r}
		grid := renderedCellGrid(m.View().Content)
		style := muted
		switch state {
		case "running", "paused", "restarting":
			style = activeStyle
		case "exited", "created", "dead":
			style = danger
		}
		tableW := m.width - 21 - min(52, 32+max(0, m.width-112)/3) - 1
		cell := grid[12][20+tableW-17]
		if !equalRenderedColor(cell.Style.Fg, style.GetForeground()) || !equalRenderedColor(cell.Style.Bg, selectedStyle.GetBackground()) {
			t.Fatalf("state %q lost semantic foreground or selection background", state)
		}
	}
}
