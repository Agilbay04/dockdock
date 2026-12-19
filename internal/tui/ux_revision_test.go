package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func uxModel() *Model {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width = 144
	m.height = 42
	m.rows[docker.Containers] = fixtureRows()
	return m
}

func TestHelpGroupedContextualAndScrollableToSafety(t *testing.T) {
	m := uxModel()
	m.width = 90
	m.height = 24
	m.section = docker.Compose
	key(m, "?")
	text := ansi.Strip(m.View().Content)
	for _, s := range []string{"COMPOSE ACTIONS", "u", "Up", "Scroll", "Close"} {
		if !strings.Contains(text, s) {
			t.Fatalf("help missing %q", s)
		}
	}
	key(m, "end")
	text = ansi.Strip(m.View().Content)
	if !strings.Contains(text, "Force-removing resources is disabled") || !strings.Contains(text, "Close") {
		t.Fatal("bottom safety/close unreachable")
	}
	if m.pane.offset == 0 {
		t.Fatal("help did not scroll")
	}
	m.Update(renderedClick(t, m.View(), "[ Close ]")())
	if m.pane.mode != "" {
		t.Fatal("close")
	}
}

func TestContextActionKeysReachSelectedTarget(t *testing.T) {
	cases := []struct {
		s         docker.Section
		key, kind string
	}{{docker.Containers, "s", "legacy:start"}, {docker.Containers, "S", "legacy:stop"}, {docker.Containers, "R", "legacy:restart"}, {docker.Containers, "d", "legacy:remove"}, {docker.Containers, "x", "container.exec"}, {docker.Compose, "u", "compose.up"}, {docker.Compose, "D", "compose.down"}, {docker.Compose, "p", "compose.ps"}, {docker.Compose, "l", "compose.logs"}, {docker.Compose, "x", "compose.exec"}, {docker.Images, "p", "image.pull"}, {docker.Images, "h", "image.history"}}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			f := &fakeOperations{}
			m := NewModel(context.Background(), f, "default", "endpoint")
			m.width = 144
			m.height = 42
			m.section = tc.s
			r := fixtureRows()[0]
			r.Kind = tc.s
			// Dispatch fixtures must describe a state in which the action is meaningful.
			if tc.kind == "legacy:stop" || tc.kind == "legacy:restart" || tc.kind == "container.exec" {
				r.State = "running"
			}
			if tc.s == docker.Compose {
				r.State = "running(1)"
				r.Project = &docker.ComposeProject{Name: r.Name, Registered: true, Endpoint: m.endpoint}
			}
			m.rows[tc.s] = []docker.Resource{r}
			key(m, "/")
			key(m, "demo")
			m.Update(renderedClick(t, m.View(), r.Name)())
			if !strings.Contains(ansi.Strip(m.View().Content), tc.key+" ") {
				t.Fatalf("action %s absent from contextual bar", tc.key)
			}
			cmd := key(m, tc.key)
			if strings.HasPrefix(tc.kind, "legacy:") {
				if m.pending == nil || m.pending.Resource.Key != r.Key {
					t.Fatal("legacy target not captured")
				}
				return
			}
			if m.form != nil {
				if m.form.spec.kind != tc.kind {
					t.Fatal("wrong form")
				}
				return
			}
			if cmd == nil {
				t.Fatalf("%s did not dispatch %s", tc.key, tc.kind)
			}
			m.Update(cmd())
			if len(f.drafts) != 1 || f.drafts[0].Kind != tc.kind || f.drafts[0].Resource.Key != r.Key {
				t.Fatal("operation not pinned")
			}
		})
	}
}

func TestPullExamplesAreHintsNotValues(t *testing.T) {
	m := uxModel()
	m.section = docker.Images
	key(m, "n")
	if m.form.values["reference"] != "" {
		t.Fatal("example was submitted as value")
	}
	text := ansi.Strip(m.View().Content)
	for _, hint := range []string{"nginx:alpine", "postgres:17", "ghcr.io/example/demo:1.0", "confirmation"} {
		if !strings.Contains(text, hint) {
			t.Fatalf("missing example/hint %s", hint)
		}
	}
}

func TestSingleLineFormsAndSearchMiddleEditing(t *testing.T) {
	m := uxModel()
	m.section = docker.Images
	key(m, "n")
	m.Update(tea.PasteMsg{Content: "nginx:alpine"})
	physical(m, tea.KeyHome, 0)
	physical(m, tea.KeyRight, 0)
	key(m, "X")
	if got := m.form.values["reference"]; got != "nXginx:alpine" {
		t.Fatalf("middle insertion %q", got)
	}
	physical(m, tea.KeyBackspace, 0)
	physical(m, tea.KeyDelete, 0)
	if got := m.form.values["reference"]; got != "ninx:alpine" {
		t.Fatalf("delete at caret %q", got)
	}
	key(m, "esc")
	key(m, "/")
	m.Update(tea.PasteMsg{Content: "🇺x🇸"})
	physical(m, tea.KeyHome, 0)
	physical(m, tea.KeyRight, 0)
	physical(m, tea.KeyDelete, 0)
	physical(m, tea.KeyBackspace, 0)
	if m.filter[docker.Images] != "" {
		t.Fatalf("post-delete joined flag split: %q", m.filter[docker.Images])
	}
	m.Update(tea.PasteMsg{Content: strings.Repeat("prefix", 30) + "end"})
	if !strings.Contains(ansi.Strip(m.View().Content), "end▏") {
		t.Fatal("search caret scrolled out")
	}
	key(m, "enter")
	if m.filtering {
		t.Fatal("search accept")
	}
}

func TestFormsAndEditorExposeActualFocusedButton(t *testing.T) {
	m := uxModel()
	m.section = docker.Images
	key(m, "p")
	physical(m, tea.KeyTab, 0)
	if !strings.Contains(ansi.Strip(m.View().Content), "Focused: Review") {
		t.Fatal("form focus label absent")
	}
	physical(m, tea.KeyTab, 0)
	v := m.View()
	if !strings.Contains(ansi.Strip(v.Content), "Focused: Cancel") {
		t.Fatal("form focus mismatch")
	}
	c := newCanvas(80, 10)
	c.focus = "cancel"
	c.hover = "ok"
	c.button(1, 1, "OK", hitRegion{id: "ok"})
	c.button(20, 1, "Cancel", hitRegion{id: "cancel"})
	if fmt.Sprint(c.styles[c.cells[100].style].GetBackground()) != fmt.Sprint(selectedStyle.GetBackground()) || fmt.Sprint(c.styles[c.cells[81].style].GetBackground()) == fmt.Sprint(selectedStyle.GetBackground()) {
		t.Fatal("hover/focus colors inverted")
	}
	key(m, "enter")
	if m.form != nil || m.preparing {
		t.Fatal("Enter did not cancel")
	}
	d, p := editorFixture(t)
	m = NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
	key(m, "e")
	m.Update(key(m, "enter")())
	key(m, "e")
	key(m, "tab")
	if !strings.Contains(ansi.Strip(m.View().Content), "Focused: SAVE") {
		t.Fatal("editor save focus label absent")
	}
}

func TestConfirmationFocusIsNotHover(t *testing.T) {
	c := newCanvas(80, 10)
	c.hover = ""
	c.button(1, 1, "OK", hitRegion{id: "ok"})
	c.button(20, 1, "Cancel", hitRegion{id: "cancel"})
	if fmt.Sprint(c.styles[c.cells[1*80+1].style].GetBackground()) == fmt.Sprint(selectedStyle.GetBackground()) {
		t.Fatal("unfocused OK looks selected")
	}
	m := uxModel()
	key(m, "d")
	v := m.View()
	if !strings.Contains(ansi.Strip(v.Content), "Focused: Cancel") {
		t.Fatal("focus label")
	}
	motion := v.OnMouse(tea.MouseMotionMsg{X: 23, Y: 5})
	if motion != nil {
		m.Update(motion())
	}
	if m.confirmOK {
		t.Fatal("hover changed Enter target")
	}
	m.Update(renderedClick(t, m.View(), "[ Cancel ]")())
	if m.pending != nil || m.busy {
		t.Fatal("Cancel click")
	}
	key(m, "d")
	physical(m, tea.KeyTab, 0)
	if !m.confirmOK {
		t.Fatal("Tab focus")
	}
	if key(m, "enter") == nil {
		t.Fatal("focused OK not invoked")
	}
}

func TestContainersExistingOnlyNoHiddenNew(t *testing.T) {
	for _, s := range []docker.Section{docker.Containers} {
		m := uxModel()
		m.section = s
		key(m, "n")
		if m.form != nil || m.preparing {
			t.Fatalf("%s n opens creation", s)
		}
		for _, spec := range specs(s) {
			if !spec.target {
				t.Fatalf("%s exposes %s", s, spec.kind)
			}
		}
		v := ansi.Strip(m.View().Content)
		for _, bad := range []string{"[ Create ]", "[ Register ]", "Run container"} {
			if strings.Contains(v, bad) {
				t.Fatalf("exposes %s", bad)
			}
		}
	}
}

func TestVisualNavigationMatchesNumbersAndTab(t *testing.T) {
	order := []docker.Section{docker.Containers, docker.Compose, docker.Images, docker.Volumes, docker.Networks}
	m := uxModel()
	for i, s := range order {
		key(m, fmt.Sprint(i+1))
		if m.section != s {
			t.Fatalf("number %d selected %s, want %s", i+1, m.section, s)
		}
	}
	m.section = docker.Containers
	for _, s := range append(order[1:], docker.Containers) {
		physical(m, tea.KeyTab, 0)
		if m.section != s {
			t.Fatalf("Tab selected %s want %s", m.section, s)
		}
	}
	physical(m, tea.KeyTab, tea.ModShift)
	if m.section != docker.Networks {
		t.Fatal("reverse visual order")
	}
	text := ansi.Strip(m.View().Content)
	for i, s := range order {
		if !strings.Contains(text, fmt.Sprintf("%d  %s", i+1, s)) {
			t.Fatalf("sidebar number for %s", s)
		}
	}
}

func TestChoiceCyclingAndIndependentFieldCarets(t *testing.T) {
	m := uxModel()
	m.section = docker.Networks
	key(m, "n")
	key(m, "abc")
	physical(m, tea.KeyLeft, 0)
	key(m, "tab")
	physical(m, tea.KeyLeft, 0)
	if m.form.values["driver"] != "ipvlan" {
		t.Fatal("choice left should cycle backwards", m.form.values["driver"])
	}
	key(m, "shift+tab")
	key(m, "X")
	if m.form.values["name"] != "abXc" {
		t.Fatal("field caret was lost", m.form.values["name"])
	}
}

func TestSingleLineGraphemesCRLFPasteAndSecretViewport(t *testing.T) {
	for _, original := range []string{"🇺x🇸", "áx😀", "1️⃣x👩‍💻", "A\r\nB"} {
		t.Run(original, func(t *testing.T) {
			value := original
			cursor := len([]rune(value))
			for _, k := range []string{"left", "backspace", "delete", "home", "right", "end"} {
				editLine(&value, &cursor, k, "", 8192)
				if cursor != snapGrapheme(value, cursor, false) {
					t.Fatalf("%s invalid boundary", k)
				}
			}
		})
	}
	value := ""
	cursor := 0
	editLine(&value, &cursor, "", "a\r\nb", 8192)
	if strings.ContainsAny(value, "\r\n") {
		t.Fatal("single-line CRLF paste left a line terminator")
	}
	view := lineView("private-value", 6, 8, true, true)
	if strings.Contains(view, "private") || !strings.Contains(view, "▏") {
		t.Fatal("secret/caret leaked", view)
	}
}

func TestCompactViewDoesNotAdvertiseOtherPanelsActions(t *testing.T) {
	m := uxModel()
	m.width = 70
	m.section = docker.Images
	if strings.Contains(ansi.Strip(m.View().Content), "t stats") {
		t.Fatal("compact Images advertises container-only actions")
	}
}

func TestEveryAdvertisedActionHasRealDispatch(t *testing.T) {
	for _, s := range visualSections {
		for _, b := range actionBindings(s) {
			if b.kind == "local:compose.source" {
				continue
			} // Full real file backend exercised separately.
			t.Run(s.String()+"/"+b.key, func(t *testing.T) {
				f := &fakeOperations{}
				m := NewModel(context.Background(), f, "default", "endpoint")
				m.width = 144
				m.height = 42
				m.section = s
				r := fixtureRows()[0]
				r.Kind = s
				if b.kind == "legacy:stop" || b.kind == "legacy:restart" || b.kind == "container.exec" || b.kind == "view:stats" {
					r.State = "running"
				}
				if s == docker.Compose {
					r.State = "running(1)"
					if b.kind == "compose.start" {
						r.State = "exited(1)"
					}
					r.Project = &docker.ComposeProject{Name: r.Name, Registered: true, Endpoint: m.endpoint}
				}
				m.rows[s] = []docker.Resource{r}
				cmd := key(m, b.key)
				if strings.HasPrefix(b.kind, "legacy:") {
					if m.pending == nil {
						t.Fatal("not reachable")
					}
					return
				}
				if strings.HasPrefix(b.kind, "view:") {
					if cmd == nil || m.pane.mode != strings.TrimPrefix(b.kind, "view:") {
						t.Fatal("view not reached")
					}
					return
				}
				if m.form != nil {
					if m.form.spec.kind != b.kind {
						t.Fatal("wrong form")
					}
					return
				}
				if cmd == nil {
					t.Fatal("operation not reached")
				}
				m.Update(cmd())
				if len(f.drafts) != 1 || f.drafts[0].Kind != b.kind {
					t.Fatal("wrong dispatch")
				}
			})
		}
	}
}

func TestHelpWheelClampsAndCanImmediatelyReverse(t *testing.T) {
	m := uxModel()
	m.height = 24
	key(m, "?")
	m.Update(wheelMsg{token: m.modalID, owner: m.wheelOwner(), delta: 1000, pane: true})
	end := max(0, len(m.paneLines())-m.paneCapacity())
	if m.pane.offset != end {
		t.Fatal("wheel overscroll leaves invisible offset", m.pane.offset, end)
	}
	m.Update(wheelMsg{token: m.modalID, owner: m.wheelOwner(), delta: -1, pane: true})
	if m.pane.offset != end-1 {
		t.Fatal("wheel cannot immediately reverse")
	}
}
