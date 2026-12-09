package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"testing"
)

type fakeBackend struct {
	lists   int
	views   int
	actions []docker.Action
	rows    []docker.Resource
}

func (f *fakeBackend) List(context.Context, docker.Section) ([]docker.Resource, error) {
	f.lists++
	return append([]docker.Resource{}, f.rows...), nil
}

func (f *fakeBackend) Detail(context.Context, docker.Resource) (string, error) {
	f.views++
	return "Name: demo-web", nil
}

func (f *fakeBackend) Logs(context.Context, docker.Resource) (string, error) {
	f.views++
	return "line1\nline2", nil
}

func (f *fakeBackend) Stats(context.Context, docker.Resource) (string, error) {
	f.views++
	return "CPUPerc: 1%", nil
}

func (f *fakeBackend) Mutate(_ context.Context, a docker.Action) error {
	f.actions = append(f.actions, a)
	return nil
}

func fixtureRows() []docker.Resource {
	return []docker.Resource{{Kind: docker.Containers, Key: "abc123", ID: "abc123", Target: "abc123", Name: "demo-web", State: "exited"}, {Kind: docker.Containers, Key: "def456", ID: "def456", Target: "def456", Name: "sample-worker", State: "exited"}}
}

func key(m *Model, s string) tea.Cmd {
	k := tea.KeyPressMsg{Text: s}
	switch s {
	case " ":
		k = tea.KeyPressMsg{Code: ' ', Text: " "}
	case "enter":
		k = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		k = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		k = tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		k = tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "ctrl+c":
		k = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	_, cmd := m.Update(k)
	return cmd
}

func TestAsyncRefreshStableSelectionAndFilter(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	cmd := m.refresh(docker.Containers)
	if cmd == nil || f.lists != 0 {
		t.Fatal("refresh blocked UI or not scheduled")
	}
	if m.refresh(docker.Containers) != nil {
		t.Fatal("overlapping refresh")
	}
	m.Update(cmd())
	if f.lists != 1 || f.views != 0 {
		t.Fatal("unexpected eager stats/logs", f)
	}
	key(m, "j")
	if m.current().Key != "def456" {
		t.Fatal("navigation")
	}
	f.rows = []docker.Resource{fixtureRows()[1], fixtureRows()[0]}
	cmd = m.refresh(docker.Containers)
	m.Update(cmd())
	if m.current().Key != "def456" {
		t.Fatal("selection lost on reorder")
	}
	key(m, "/")
	key(m, "demo")
	key(m, "enter")
	if m.current().Key != "abc123" {
		t.Fatal("filter")
	}
	key(m, "/")
	key(m, "backspace")
	key(m, "backspace")
	key(m, "backspace")
	key(m, "backspace")
	key(m, "enter")
	if m.current().Key != "def456" {
		t.Fatal("hidden stable selection lost")
	}
	key(m, "3")
	if m.section != docker.Images {
		t.Fatal("section shortcut")
	}
	key(m, "tab")
	if m.section != docker.Volumes {
		t.Fatal("tab")
	}
	m.Update(refreshMsg{section: docker.Containers, generation: 0, rows: nil})
	if len(m.rows[docker.Containers]) != 2 {
		t.Fatal("stale refresh applied")
	}
}
