package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func renderedClick(t *testing.T, v tea.View, label string) tea.Cmd {
	t.Helper()
	for y, line := range strings.Split(v.Content, "\n") {
		plain := ansi.Strip(line)
		if at := strings.Index(plain, label); at >= 0 {
			if v.OnMouse == nil {
				t.Fatal("no rendered mouse handler")
			}
			if cmd := v.OnMouse(tea.MouseClickMsg{X: ansi.StringWidth(plain[:at]), Y: y, Button: tea.MouseLeft}); cmd != nil {
				return cmd
			}
		}
	}
	t.Fatalf("no visible control %q", label)
	return nil
}

func TestDashboardMouseBindsRenderedRow(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 32
	m.Update(m.refresh(docker.Containers)())
	v := m.View()
	if v.MouseMode == tea.MouseModeNone || v.OnMouse == nil {
		t.Fatal("dashboard does not enable real mouse")
	}
	if !strings.Contains(v.Content, "RESOURCE") || !strings.Contains(v.Content, "SELECTED") {
		t.Fatal("missing table/detail hierarchy")
	}
	cmd := renderedClick(t, v, "sample-worker")
	if cmd == nil {
		t.Fatal("row not clickable")
	}
	f.rows = []docker.Resource{fixtureRows()[1], fixtureRows()[0]}
	m.Update(m.refresh(docker.Containers)())
	m.Update(cmd())
	if m.current().Key != "def456" {
		t.Fatal("rendered row retargeted by refresh")
	}
	v = m.View()
	cmd = renderedClick(t, v, "Images")
	if cmd == nil {
		t.Fatal("sidebar not clickable")
	}
	m.Update(cmd())
	if m.section != docker.Images {
		t.Fatal("sidebar did not navigate")
	}
}
