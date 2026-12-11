package tui

import (
	"fmt"
	"image/color"
	"testing"

	"dockdock/internal/docker"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func equalRenderedColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func renderedCellGrid(text string) [][]uv.Cell {
	raw := uv.NewStyledString(text).Lines(ansi.GraphemeWidth)
	grid := make([][]uv.Cell, len(raw))
	// StyledString.Lines returns graphemes, not terminal-column placeholders.
	for y, line := range raw {
		for _, cell := range line {
			for col := 0; col < cell.Width; col++ {
				grid[y] = append(grid[y], cell)
			}
		}
	}
	return grid
}

// Decode the actual final ANSI frame with the same cell library as the TUI.
// Looking only at a selected style before overlays misses the reported holes.
func TestSelectedResourceBackgroundIsRectangular(t *testing.T) {
	for _, section := range visualSections {
		for _, size := range [][2]int{{76, 22}, {112, 30}, {144, 42}, {160, 30}, {200, 48}} {
			t.Run(fmt.Sprintf("%s/%dx%d", section, size[0], size[1]), func(t *testing.T) {
				m := uxModel()
				m.width = size[0]
				m.height = size[1]
				m.section = section
				r := docker.Resource{Kind: section, Key: "demo", ID: "demo-id", Name: "demo-web", Target: "demo", State: "running", Summary: "482MB"}
				if section == docker.Compose {
					r.State = "running(2)"
					r.Project = &docker.ComposeProject{Name: "demo", Endpoint: m.endpoint}
				}
				if section == docker.Images {
					r.State = "482MB"
				}
				m.rows[section] = []docker.Resource{r}
				lines := renderedCellGrid(m.View().Content)
				tableW := m.width - 21
				if m.width >= 112 {
					tableW -= min(52, 32+max(0, m.width-112)/3) + 1
				}
				height := 1
				if section == docker.Containers || section == docker.Images {
					height = 2
				}
				for y := 12; y < 12+height; y++ {
					for x := 21; x < 20+tableW-1; x++ {
						if !equalRenderedColor(lines[y][x].Style.Bg, selectedStyle.GetBackground()) {
							t.Fatalf("selected rectangle hole at (%d,%d), glyph=%q bg=%v want=%v", x, y, lines[y][x].Content, lines[y][x].Style.Bg, selectedStyle.GetBackground())
						}
					}
					for _, x := range []int{20, 20 + tableW - 1} {
						if equalRenderedColor(lines[y][x].Style.Bg, selectedStyle.GetBackground()) {
							t.Fatalf("selection bleeds onto border (%d,%d)", x, y)
						}
					}
				}
			})
		}
	}
}
