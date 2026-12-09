package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestPostActionRefreshWaitsForInflightList(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.Update(m.refresh(docker.Containers)())
	old := m.refresh(docker.Containers)
	a, _ := docker.NewAction("start", fixtureRows()[0], "endpoint")
	_, cmd := m.Update(actionMsg{action: a})
	if cmd != nil {
		t.Fatal("post-action refresh overlaps in-flight list")
	}
	_, cmd = m.Update(old())
	if cmd == nil {
		t.Fatal("post-action refresh was dropped")
	}
	if f.lists != 2 {
		t.Fatal("synchronous request")
	}
	m.Update(cmd())
	if f.lists != 3 {
		t.Fatal("missing fresh list")
	}
}

func TestConfirmationCannotExecuteWhenFullPromptHidden(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.Update(m.refresh(docker.Containers)())
	key(m, "s")
	key(m, "tab")
	m.Update(tea.WindowSizeMsg{Width: 36, Height: 10})
	if key(m, "enter") != nil || m.pending == nil {
		t.Fatal("action can execute with clipped confirmation")
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if key(m, "enter") == nil {
		t.Fatal("resized full confirmation blocked")
	}
}
