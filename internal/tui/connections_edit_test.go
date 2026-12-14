package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

// Edit opens the same 4-field form prefilled from the captured row with a
// read-only Name ("name is fixed"), reviews with default Cancel, and only the
// reviewed input reaches the backend. Success refreshes and keeps selection on
// the updated identity.
func TestConnectionsEditPrefillReviewSubmitVertical(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	m.Update(renderedClick(t, m.View(), "[ Edit ]")())
	if m.connections.mode != "edit" {
		t.Fatal("edit form not open")
	}
	if m.connections.values != [4]string{"demo", "demo.example", "", ""} {
		t.Fatal("prefill wrong", m.connections.values)
	}
	text := ansi.Strip(m.View().Content)
	for _, s := range []string{"EDIT", "Name", "fixed", "Host", "User", "Port", "Review", "Cancel", "demo"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing fixed-name hint/control", s, text)
		}
	}
	// Name is fixed: caret edits on the name row never rewrite it.
	physical(m, tea.KeyTab, tea.ModShift)
	key(m, "zzz")
	physical(m, 'u', tea.ModCtrl)
	if m.connections.values[0] != "demo" {
		t.Fatal("name mutated", m.connections.values)
	}
	physical(m, tea.KeyTab, 0)
	physical(m, 'u', tea.ModCtrl)
	key(m, "demo2.example")
	key(m, "tab")
	key(m, "operator")
	key(m, "tab")
	key(m, "2222")
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	if len(b.calls) != 0 {
		t.Fatal("review updated context")
	}
	text = ansi.Strip(m.View().Content)
	for _, s := range []string{"Edit context", "fixed", "ssh://operator@demo2.example:2222", "Docker CLI", "metadata", "known_hosts"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing review scope", s, text)
		}
	}
	// Captured REVIEW dialog defaults to Cancel: Enter writes nothing.
	key(m, "enter")
	if m.connections.mode != "edit" || len(b.calls) != 0 {
		t.Fatal("default Cancel wrote metadata", m.connections.mode, b.calls)
	}
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	key(m, "tab")
	cmd := key(m, "enter")
	if cmd == nil || len(b.calls) != 0 {
		t.Fatal("edit not asynchronous")
	}
	msg := cmd()
	if b.input != (docker.SSHConnection{Name: "demo", Host: "demo2.example", User: "operator", Port: "2222"}) {
		t.Fatal("wrong submitted input", b.input)
	}
	if b.captured.Identity != "demo-id" || b.captured.Name != "demo" {
		t.Fatal("wrong captured target", b.captured)
	}
	_, list := m.Update(msg)
	if m.endpoint != "old" {
		t.Fatal("edit switched endpoint")
	}
	// Success refreshes the list keeping selection on the same (new) identity.
	if list == nil {
		t.Fatal("edit success did not schedule refresh")
	}
	m.Update(list())
	if m.connections.mode != "" || m.connections.rows[m.connections.selected].Identity != "demo-id-edited" {
		t.Fatal("selection lost after edit", m.connections.selected, m.connections.rows)
	}
}

// All 7 action buttons (8 keyboard stops including the row list) must stay
// visible, mouse-reachable and inside the terminal at minimum sizes.
func TestConnectionsEightActionModalFitsMinimumSizes(t *testing.T) {
	for _, size := range [][2]int{{76, 22}, {80, 24}, {76, 25}} {
		b := connectionFixture()
		m := NewModel(context.Background(), b, "local", "old")
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.Update(physical(m, tea.KeyF2, 0)())
		v := m.View()
		for _, label := range []string{"[ Test ]", "[ Connect ]", "[ Edit ]", "[ Add SSH ]", "[ Remove ]", "[ Refresh ]", "[ Close ]"} {
			if renderedClick(t, v, label) == nil {
				t.Fatal("not mouse-reachable", label, size)
			}
		}
		for _, line := range strings.Split(ansi.Strip(v.Content), "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("width overflow", size)
			}
		}
		for stop := 0; stop < 8; stop++ {
			if m.connections.focus != stop%8 {
				t.Fatal("tab order", stop, m.connections.focus, size)
			}
			key(m, "tab")
		}
		if m.connections.focus != 0 {
			t.Fatal("tab cycle", m.connections.focus, size)
		}
		want := map[int]string{3: "add", 4: "edit", 5: "remove"}
		for stop := 0; stop <= 7; stop++ {
			b := connectionFixture()
			m := NewModel(context.Background(), b, "local", "old")
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m.Update(physical(m, tea.KeyF2, 0)())
			b.calls = nil
			for i := 0; i < stop; i++ {
				key(m, "tab")
			}
			cmd := key(m, "enter")
			switch stop {
			case 0, 2:
				if cmd == nil {
					t.Fatal("Connect binding unreachable", stop, size)
				}
				m.Update(cmd())
			case 1:
				if cmd == nil {
					t.Fatal("Test binding unreachable", size)
				}
				m.Update(cmd())
			case 6:
				if cmd == nil {
					t.Fatal("Refresh binding unreachable", size)
				}
				m.Update(cmd())
			case 7:
				if m.connections != nil {
					t.Fatal("Close binding unreachable", size)
				}
			default:
				if m.connections == nil || m.connections.mode != want[stop] {
					t.Fatal("form binding", stop, size)
				}
			}
		}
	}
}

// Edit is disabled with a visible reason for default, app-active, plus-named
// and non-SSH rows; guarded clicks never reach the backend.
func TestConnectionsEditGuardsDisabledWithReason(t *testing.T) {
	for _, target := range []struct {
		row  docker.Connection
		want string
	}{
		{docker.Connection{Name: "default", Kind: "Local", Address: "unix:///var/run/docker.sock", Identity: "d-id"}, "default"},
		{docker.Connection{Name: "local", Kind: "SSH", Address: "ssh://demo.example", Identity: "different"}, "Local"},
		{docker.Connection{Name: "alias", Kind: "SSH", Address: "ssh://demo.example", Identity: "old"}, "Local"},
		{docker.Connection{Name: "qa+plus", Kind: "SSH", Address: "ssh://demo.example", Identity: "plus-id"}, "name"},
		{docker.Connection{Name: "spare", Kind: "Local", Address: "unix:///demo.sock", Identity: "spare-id"}, "SSH"},
	} {
		b := connectionFixture()
		b.connections = []docker.Connection{target.row}
		m := NewModel(context.Background(), b, "local", "old")
		m.Update(physical(m, tea.KeyF2, 0)())
		b.calls = nil
		m.Update(renderedClick(t, m.View(), "[ Edit ]")())
		if m.connections.mode == "edit" || !strings.Contains(m.connections.err, target.want) {
			t.Fatal("guarded edit opened", target, m.connections.err)
		}
		if m.connectionsClick(hitRegion{id: "connection-ok", token: m.modalID}) != nil || len(b.calls) != 0 {
			t.Fatal("guarded edit reached backend", target)
		}
	}
}

// A stale captured row (identity changed, or modal closed/reopened) can never
// edit another connection; a failed edit keeps old metadata and shows only a
// generic error.
func TestConnectionsEditStaleRefusedAndFailureKeepsOld(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.Update(renderedClick(t, m.View(), "[ Edit ]")())
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	key(m, "tab")
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("missing update request")
	}
	// Close/reopen before the queued result runs: nothing may be edited.
	key(m, "esc")
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	m.Update(cmd())
	if len(b.calls) != 0 || m.connections.mode != "" {
		t.Fatal("stale queued edit reached backend", b.calls, m.connections.mode)
	}
	// Row identity changed under the modal: review and approval both refuse.
	m.Update(renderedClick(t, m.View(), "[ Edit ]")())
	m.connections.rows[0].Identity = "replaced"
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	if m.connections.mode != "edit" || m.connections.err == "" {
		t.Fatal("review opened for changed row")
	}
	m.connections.rows[0].Identity = "demo-id"
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	key(m, "tab")
	m.connections.rows[0].Identity = "replaced"
	if _, cmd := m.Update(renderedClick(t, m.View(), "[ OK ]")()); cmd != nil {
		t.Fatal("changed identity approved")
	}
	key(m, "esc")
	// Failure keeps old metadata and shows a generic error.
	m.connections.rows[0].Identity = "demo-id"
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	key(m, "tab")
	b.err = errors.New("unreachable")
	cmd = key(m, "enter")
	if cmd == nil {
		t.Fatal("missing failure path")
	}
	msg := cmd()
	_, list := m.Update(msg)
	if list != nil {
		t.Fatal("failed edit refreshed metadata")
	}
	if m.connections.mode != "update" || m.connections.err == "" || m.connections.rows[0].Identity != "demo-id" {
		t.Fatal("failure lost old metadata", m.connections.mode, m.connections.err, m.connections.rows)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "unreachable") {
		t.Fatal("failure hidden")
	}
}

// Review Cancel (Esc) returns to the prefilled form without writes; the form
// never mutates the backend by itself.
func TestConnectionsEditReviewCancelKeepsForm(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	m.Update(renderedClick(t, m.View(), "[ Edit ]")())
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	key(m, "esc")
	if m.connections.mode != "edit" || m.connections.values[1] != "demo.example" || len(b.calls) != 0 {
		t.Fatal("esc left review badly", m.connections.mode, m.connections.values, b.calls)
	}
	key(m, "esc")
	if m.connections.mode != "" || len(b.calls) != 0 {
		t.Fatal("esc left form badly", m.connections.mode, b.calls)
	}
}
