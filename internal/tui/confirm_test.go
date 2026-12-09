package tui

import (
	"context"
	"dockdock/internal/docker"
	"reflect"
	"testing"
)

func TestConfirmationCancellationAndImmutableRefreshRace(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.Update(m.refresh(docker.Containers)())
	key(m, "d")
	if m.pending == nil {
		t.Fatal("no prompt")
	}
	key(m, "enter")
	if m.pending != nil || len(f.actions) != 0 {
		t.Fatal("default Cancel")
	}
	key(m, "d")
	captured := *m.pending
	f.rows = []docker.Resource{fixtureRows()[1]}
	m.Update(m.refresh(docker.Containers)())
	key(m, "tab")
	if key(m, "enter") != nil || len(f.actions) != 0 {
		t.Fatal("disappeared captured target accepted")
	}
	f.rows = fixtureRows()
	m.Update(m.refresh(docker.Containers)())
	cmd := key(m, "enter")
	if cmd == nil || !m.busy {
		t.Fatal("not asynchronous")
	}
	msg := cmd()
	if len(f.actions) != 1 || !reflect.DeepEqual(f.actions[0], captured) {
		t.Fatal("retargeted")
	}
	_, refresh := m.Update(msg)
	if m.busy || refresh == nil {
		t.Fatal("no refresh")
	}
	key(m, "s")
	key(m, "tab")
	if key(m, "enter") == nil {
		t.Fatal("focused OK rejected")
	}
}
