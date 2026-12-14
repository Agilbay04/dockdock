package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestConnectionsNoopNavigationPreservesRenderedMouseCallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		last bool
		code rune
	}{
		{"home at first", false, tea.KeyHome},
		{"end at last", true, tea.KeyEnd},
		{"up at first", false, tea.KeyUp},
		{"down at last", true, tea.KeyDown},
		{"page up at first", false, tea.KeyPgUp},
		{"page down at last", true, tea.KeyPgDown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := connectionFixture()
			m := NewModel(context.Background(), b, "local", "old")
			t.Cleanup(m.Close)
			m.Update(physical(m, tea.KeyF2, 0)())
			if tc.last {
				physical(m, tea.KeyEnd, 0)
			}
			target := m.connections.rows[m.connections.selected]
			view := m.View()
			token := m.modalID
			physical(m, tc.code, 0)
			if m.View().Content != view.Content {
				t.Fatal("boundary navigation changed the rendered content")
			}
			// Bubble Tea retains lastView.OnMouse when identical content skips
			// rendering. Invoke that original callback after the physical key.
			_, cmd := m.Update(renderedClick(t, view, "[ Connect ]")())
			if cmd == nil {
				t.Fatalf("unchanged rendered Connect was ignored (token %d -> %d)", token, m.modalID)
			}
			cmd()
			if b.captured != target {
				t.Fatalf("connected different target: got %+v, want %+v", b.captured, target)
			}
		})
	}
}

func TestConnectionsSelectedRowPreservesRenderedMouseCallback(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	t.Cleanup(m.Close)
	m.Update(physical(m, tea.KeyF2, 0)())
	target := m.connections.rows[0]
	view := m.View()
	token := m.modalID
	m.Update(renderedClick(t, view, target.Name)())
	if m.View().Content != view.Content {
		t.Fatal("clicking selected, focused row changed rendered content")
	}
	if m.modalID != token {
		t.Fatal("no-op selected-row click changed token")
	}
	_, cmd := m.Update(renderedClick(t, view, "[ Connect ]")())
	if cmd == nil {
		t.Fatalf("original Connect callback ignored after selected-row click (token %d -> %d)", token, m.modalID)
	}
	cmd()
	if b.captured != target {
		t.Fatalf("connected different target: got %+v, want %+v", b.captured, target)
	}
}

func TestConnectionsRowClickRevalidatesTargetAndInvalidatesChanges(t *testing.T) {
	for _, change := range []string{"selection", "focus", "changed identity", "empty identity"} {
		t.Run(change, func(t *testing.T) {
			b := connectionFixture()
			m := NewModel(context.Background(), b, "local", "old")
			t.Cleanup(m.Close)
			m.Update(physical(m, tea.KeyF2, 0)())
			if change == "focus" {
				physical(m, tea.KeyTab, 0)
			}
			view := m.View()
			token := m.modalID
			index := 0
			if change == "selection" {
				index = 1
			}
			row := renderedClick(t, view, m.connections.rows[index].Name)
			switch change {
			case "changed identity":
				m.connections.rows[index].Identity = "replacement-id"
			case "empty identity":
				m.connections.rows[index].Identity = ""
			}
			m.Update(row())
			if m.modalID <= token {
				t.Fatal("changed row identity/selection/focus did not invalidate old callback")
			}
			if m.connections.selected != index || m.connections.focus != 0 {
				t.Fatal("valid selection/focus change not applied")
			}
			if _, cmd := m.Update(renderedClick(t, view, "[ Connect ]")()); cmd != nil {
				t.Fatal("old Connect callback accepted after meaningful change")
			}
		})
	}
}

func TestConnectionsStaleRowDoesNotSelectReplacement(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	t.Cleanup(m.Close)
	m.Update(physical(m, tea.KeyF2, 0)())
	row := renderedClick(t, m.View(), m.connections.rows[1].Name)
	m.connections.rows[1].Identity = "replacement-id"
	m.Update(row())
	if m.connections.selected != 0 {
		t.Fatal("stale row callback selected replacement identity")
	}
}

func TestConnectionsMeaningfulTransitionsRejectRenderedMouseCallback(t *testing.T) {
	for _, transition := range []string{"selection round trip", "close reopen", "resize round trip", "mode round trip"} {
		t.Run(transition, func(t *testing.T) {
			b := connectionFixture()
			m := NewModel(context.Background(), b, "local", "old")
			t.Cleanup(m.Close)
			m.Update(physical(m, tea.KeyF2, 0)())
			view := m.View()
			token := m.modalID
			switch transition {
			case "selection round trip":
				physical(m, tea.KeyEnd, 0)
				if m.modalID <= token {
					t.Fatal("selection change did not advance token")
				}
				physical(m, tea.KeyHome, 0)
			case "close reopen":
				physical(m, tea.KeyEscape, 0)
				m.Update(physical(m, tea.KeyF2, 0)())
			case "resize round trip":
				w, h := m.width, m.height
				m.Update(tea.WindowSizeMsg{Width: w + 1, Height: h + 1})
				m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			case "mode round trip":
				m.startConnectionAdd()
				physical(m, tea.KeyEscape, 0)
			}
			if m.modalID <= token {
				t.Fatal("meaningful transition did not advance token")
			}
			b.calls = nil
			if _, cmd := m.Update(renderedClick(t, view, "[ Connect ]")()); cmd != nil {
				t.Fatal("stale rendered Connect was accepted")
			}
			if len(b.calls) != 0 || m.connections.loading {
				t.Fatal("stale callback dispatched a connection request")
			}
		})
	}
}
