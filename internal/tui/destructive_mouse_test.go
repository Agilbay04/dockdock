package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestDestructiveMouseConfirmRequiresLiveRenderedTarget(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.Update(m.refresh(docker.Containers)())
	key(m, "d")
	v := m.View()
	click := renderedClick(t, v, "[ OK ]")
	// Explicit OK is sufficient; disappearance must still reject it.
	m.Update(tea.PasteMsg{Content: "demo-web"})
	f.rows = []docker.Resource{fixtureRows()[1]}
	m.Update(m.refresh(docker.Containers)())
	if _, cmd := m.Update(click()); cmd != nil {
		t.Fatal("disappeared target accepted by mouse confirmation")
	}
	if len(f.actions) != 0 {
		t.Fatal("unexpected mutation")
	}
}
