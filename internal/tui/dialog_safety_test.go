package tui

import (
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestLifecycleConfirmationWrapsInsideActualModal(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	f.rows[0].Name = strings.Repeat("demo-web", 14)
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 24
	m.Update(m.refresh(docker.Containers)())
	key(m, "s")
	for _, line := range m.confirmationLines() {
		if lipgloss.Width(line) > m.confirmWidth() {
			t.Fatal("confirmation line clipped by actual modal")
		}
	}
}

func TestNewConfirmationFailsClosedOnNarrowResize(t *testing.T) {
	f := &fakeOperations{}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.pendingOp = &docker.Operation{Draft: docker.Draft{Kind: "volume.create"}, Preview: []string{"Create demo-web"}}
	m.modalID = 1
	v := m.View()
	click := renderedClick(t, v, "[ OK ]")
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	key(m, "tab")
	if cmd := key(m, "enter"); cmd != nil {
		t.Fatal("invisible narrow confirmation executed")
	}
	if _, cmd := m.Update(click()); cmd != nil {
		t.Fatal("stale pre-resize click executed")
	}
	if !strings.Contains(m.View().Content, "Resize") {
		t.Fatal("missing narrow modal guidance")
	}
}
