package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestKeyboardActionsMenuAndCheckboxForm(t *testing.T) {
	f := &fakeOperations{}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.section = docker.Images
	key(m, "a")
	if !m.menu {
		t.Fatal("Actions has no keyboard path")
	}
	for i, s := range specs(docker.Images) {
		if s.kind == "image.pull" {
			for range i {
				key(m, "j")
			}
			break
		}
	}
	key(m, "enter")
	if m.form == nil || m.form.spec.kind != "image.pull" {
		t.Fatal("keyboard menu did not open create")
	}
	key(m, "esc")
	m.section = docker.Networks
	key(m, "n")
	if m.form == nil {
		t.Fatal("New keyboard shortcut unavailable")
	}
	m.form.focus = 4
	key(m, " ")
	if m.form.values["internal"] != "true" {
		t.Fatalf("checkbox not keyboard-selectable: kind=%s fields=%+v values=%v", m.form.spec.kind, m.form.spec.fields, m.form.values)
	}
	m.Update(renderedClick(t, m.View(), "Internal network")())
	if m.form.values["internal"] != "false" {
		t.Fatal("checkbox not mouse-selectable")
	}
}
