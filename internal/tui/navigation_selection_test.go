package tui

import (
	"dockdock/internal/docker"
	"fmt"
	"strings"
	"testing"
)

func TestSourcePickerSelectionFillsTheWholeRow(t *testing.T) {
	for _, width := range []int{76, 144} {
		m := uxModel()
		m.width = width
		m.source = &composeEditor{picker: true, index: 1, focus: 2, project: docker.ComposeProject{Name: "demo", Files: []string{"/demo/compose.yaml", "/demo/" + strings.Repeat("界1️⃣", 20) + ".yaml"}}}
		c := newCanvas(m.width, m.height)
		m.drawSource(c)
		lines := renderedCellGrid(c.render())
		found := false
		for _, hit := range c.hits {
			if hit.id != "source-file:1" {
				continue
			}
			found = true
			for x := hit.x; x < hit.x+hit.w; x++ {
				if !equalRenderedColor(lines[hit.y][x].Style.Bg, selectedStyle.GetBackground()) {
					t.Fatalf("picker width%d selection hole at%d", width, x)
				}
			}
		}
		if !found {
			t.Fatal("selected picker hit missing")
		}
		if m.source.focus != 2 || m.source.index != 1 {
			t.Fatal("drawing changed file selection or button focus")
		}
	}
}

func TestSidebarSelectionMatchesItsTwoLineHitRegion(t *testing.T) {
	for _, section := range visualSections {
		for _, height := range []int{22, 23, 24, 42} {
			t.Run(fmt.Sprintf("%s/%d", section, height), func(t *testing.T) {
				m := uxModel()
				m.section = section
				m.height = height
				grid := renderedCellGrid(m.View().Content)
				step := 3
				if height <= 24 {
					step = 2
				}
				y := 5 + (visualNumber(section)-1)*step
				for row := y; row < y+2; row++ {
					for x := 2; x < 18; x++ {
						if !equalRenderedColor(grid[row][x].Style.Bg, selectedStyle.GetBackground()) {
							t.Fatalf("sidebar tile hole (%d,%d)", x, row)
						}
					}
				}
			})
		}
	}
}
