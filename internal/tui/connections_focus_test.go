package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestConnectionsFinalANSIInputFocusAndCaret(t *testing.T) {
	m := NewModel(context.Background(), connectionFixture(), "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.startConnectionAdd()
	m.Update(tea.PasteMsg{Content: "A👩‍💻e\u0301界"})
	physical(m, tea.KeyHome, 0)
	physical(m, tea.KeyRight, 0)
	physical(m, tea.KeyDelete, 0)
	physical(m, tea.KeyEnd, 0)
	physical(m, tea.KeyBackspace, 0)
	m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	if m.connections.values[0] != "Ae\u0301z" {
		t.Fatal("grapheme editing", m.connections.values[0])
	}
	for focus := 0; focus < 6; focus++ {
		c := newCanvas(m.width, m.height)
		m.drawConnections(c)
		grid := renderedCellGrid(m.View().Content)
		carets := strings.Count(ansi.Strip(m.View().Content), "▏")
		want := 0
		if focus < 4 {
			want = 1
		}
		if carets != want {
			t.Fatal("caret leaked from field", focus, carets)
		}
		for _, hit := range c.hits {
			if hit.id != "connection-field" {
				continue
			}
			for x := hit.x; x < hit.x+hit.w; x++ {
				selected := equalRenderedColor(grid[hit.y+1][x].Style.Bg, selectedStyle.GetBackground())
				if selected != (focus == hit.index) {
					t.Fatal("field background leak", focus, hit.index, x)
				}
			}
		}
		physical(m, tea.KeyTab, 0)
	}
	physical(m, tea.KeyHome, 0)
	m.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
	if !strings.HasPrefix(m.connections.values[0], "bA") {
		t.Fatal("physical Home insertion failed")
	}
}
func TestConnectionsCancelFocusNotStolenByHover(t *testing.T) {
	m := NewModel(context.Background(), connectionFixture(), "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.startConnectionRemove()
	v := m.View()
	ok := renderedClick(t, v, "[ OK ]")().(clickMsg).hit
	cancel := renderedClick(t, v, "[ Cancel ]")().(clickMsg).hit
	motion := v.OnMouse(tea.MouseMotionMsg{X: ok.x + 1, Y: ok.y})
	if motion == nil {
		t.Fatal("hover unavailable")
	}
	m.Update(motion())
	grid := renderedCellGrid(m.View().Content)
	for x := cancel.x; x < cancel.x+cancel.w; x++ {
		if !equalRenderedColor(grid[cancel.y][x].Style.Bg, selectedStyle.GetBackground()) {
			t.Fatal("Cancel lost final ANSI focus", x)
		}
	}
	if equalRenderedColor(grid[ok.y][ok.x].Style.Bg, selectedStyle.GetBackground()) {
		t.Fatal("hover stole OK focus")
	}
	if physical(m, tea.KeyEnter, 0) != nil || m.connections.mode != "" {
		t.Fatal("Enter did not choose Cancel")
	}
}
func TestConnectionsVisibleFooterDiscovery(t *testing.T) {
	m := NewModel(context.Background(), connectionFixture(), "local", "old")
	if !strings.Contains(m.contextualActionBar(), "F2 Connections") {
		t.Fatal("actual contextual footer omits Connections")
	}
}
