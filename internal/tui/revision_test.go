package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestRevisionButtonConfirmation(t *testing.T) {
	for _, s := range []docker.Section{docker.Containers, docker.Images, docker.Volumes, docker.Networks} {
		t.Run(s.String(), func(t *testing.T) {
			f := &fakeBackend{}
			m := NewModel(context.Background(), f, "default", "endpoint")
			m.width = 120
			m.height = 40
			r := docker.Resource{Kind: s, Key: "full-id", ID: "full-id", Name: "example", Target: "full-id", State: "exited"}
			m.rows[s] = []docker.Resource{r}
			m.section = s
			key(m, "d")
			text := m.View().Content
			if !strings.Contains(text, "[ OK ]") || strings.Contains(text, "Type exactly") {
				t.Fatal("removal must show buttons only")
			}
			if cmd := key(m, "enter"); cmd != nil || m.pending != nil {
				t.Fatal("default Cancel must close")
			}
			key(m, "d")
			key(m, "tab")
			cmd := key(m, "enter")
			if cmd == nil {
				t.Fatal("focused OK should submit")
			}
			cmd()
			if len(f.actions) != 1 || f.actions[0].Resource.ID != r.ID {
				t.Fatal("lost captured target")
			}
			if key(m, "enter") != nil {
				t.Fatal("double submitted")
			}
		})
	}
}

func TestRevisionSearchRowClickBlursPreservingQuery(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.rows[docker.Containers] = fixtureRows()
	key(m, "/")
	key(m, "demo")
	r := m.current()
	m.Update(clickMsg{hit: hitRegion{id: "select", section: docker.Containers, resource: r, token: m.modalID}})
	if m.filtering || m.filter[docker.Containers] != "demo" {
		t.Fatal("row click left search focused or lost query")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.pending == nil {
		t.Fatal("physical Delete must open removal")
	}
	key(m, "esc")
	key(m, "?")
	if m.pane.mode != "help" {
		t.Fatal("help swallowed after row click")
	}
}
