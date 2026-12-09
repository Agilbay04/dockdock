package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func physical(m *Model, code rune, mod tea.KeyMod) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	return cmd
}

func TestFocusShortcutOwnershipAndTransitions(t *testing.T) {
	for _, click := range []string{"select", "section", "help", "menu", "refresh", "action:start", "view:detail"} {
		t.Run(click, func(t *testing.T) {
			m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
			m.width = 144
			m.height = 42
			m.rows[docker.Containers] = fixtureRows()
			key(m, "/")
			key(m, "demo")
			r := m.current()
			m.Update(clickMsg{hit: hitRegion{id: click, resource: r, section: docker.Containers, token: m.modalID}})
			if m.filtering || m.filter[docker.Containers] != "demo" {
				t.Fatal("focus not transferred")
			}
		})
	}
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.rows[docker.Containers] = fixtureRows()
	key(m, "/")
	m.Update(tea.PasteMsg{Content: "d?qrsSRe12345/jk 新"})
	physical(m, tea.KeyDelete, 0)
	if m.pending != nil || m.pane.mode != "" || m.section != docker.Containers || m.filter[docker.Containers] != "d?qrsSRe12345/jk 新" {
		t.Fatal("text owner leaked")
	}
	physical(m, tea.KeyTab, 0)
	if m.filtering || m.filter[docker.Containers] == "" {
		t.Fatal("Tab should accept filter")
	}
	m.filter[docker.Containers] = ""
	physical(m, tea.KeyTab, tea.ModShift)
	if m.section != docker.Networks {
		t.Fatal("reverse Tab missing")
	}
}

func TestConfirmationPhysicalNavigationAndPasteIsolation(t *testing.T) {
	for _, navigation := range []struct {
		code rune
		mod  tea.KeyMod
	}{{tea.KeyTab, 0}, {tea.KeyTab, tea.ModShift}, {tea.KeyLeft, 0}, {tea.KeyRight, 0}, {tea.KeyUp, 0}, {tea.KeyDown, 0}} {
		t.Run(string(navigation.code), func(t *testing.T) {
			m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
			m.width = 144
			m.height = 42
			m.rows[docker.Containers] = fixtureRows()
			physical(m, tea.KeyDelete, 0)
			m.Update(tea.PasteMsg{Content: "demo-web\nyes"})
			if m.confirmOK {
				t.Fatal("paste focused OK")
			}
			physical(m, navigation.code, navigation.mod)
			if !m.confirmOK {
				t.Fatal("navigation failed")
			}
			if key(m, "enter") == nil {
				t.Fatal("OK rejected")
			}
		})
	}
}

func TestComposeSourceStaleToolbarAndNarrowDirtyGuard(t *testing.T) {
	d, p := editorFixture(t)
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	r := docker.Resource{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}
	m.rows[docker.Compose] = []docker.Resource{r}
	stale := hitRegion{id: "source", section: docker.Compose, resource: r, token: m.modalID}
	changed := r
	changed.Key = "other"
	changed.ID = "other"
	changed.Name = "other"
	changed.Target = "other"
	m.rows[docker.Compose] = []docker.Resource{changed}
	m.Update(clickMsg{hit: stale})
	if m.source != nil {
		t.Fatal("stale Source retargeted")
	}
	m.rows[docker.Compose] = []docker.Resource{r}
	key(m, "e")
	m.Update(key(m, "enter")())
	key(m, "e")
	key(m, "#")
	key(m, "esc")
	key(m, "tab")
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	key(m, "enter")
	if m.source == nil || !m.source.dirty() {
		t.Fatal("hidden discard accepted")
	}
	m.Update(tea.WindowSizeMsg{Width: 144, Height: 42})
	if !strings.Contains(m.View().Content, "DISCARD") {
		t.Fatal("lost dirty prompt")
	}
	key(m, "esc")
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	if key(m, "ctrl+s") != nil {
		t.Fatal("hidden Save accepted")
	}
}
