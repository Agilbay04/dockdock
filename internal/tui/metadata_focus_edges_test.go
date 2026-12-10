package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestAllAdvertisedBrowseShortcuts(t *testing.T) {
	for _, entry := range []struct{ k, mode string }{{"enter", "detail"}, {"l", "logs"}, {"t", "stats"}, {"?", "help"}} {
		t.Run(entry.k, func(t *testing.T) {
			m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
			m.rows[docker.Containers] = fixtureRows()
			m.rows[docker.Containers][0].State = "running"
			key(m, entry.k)
			if m.pane.mode != entry.mode {
				t.Fatal(entry.k)
			}
			key(m, "esc")
			if m.pane.mode != "" {
				t.Fatal("Esc")
			}
		})
	}
	for _, k := range []string{"s", "S", "R", "d"} {
		t.Run(k, func(t *testing.T) {
			m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
			m.rows[docker.Containers] = fixtureRows()
			if k == "S" || k == "R" {
				m.rows[docker.Containers][0].State = "running"
			}
			key(m, k)
			if m.pending == nil {
				t.Fatal(k)
			}
			key(m, "esc")
			if m.pending != nil {
				t.Fatal("Esc")
			}
		})
	}
	m := NewModel(context.Background(), &fakeOperations{}, "default", "endpoint")
	m.rows[docker.Containers] = fixtureRows()
	key(m, "a")
	if !m.menu {
		t.Fatal("a")
	}
	key(m, "esc")
	m.section = docker.Images
	key(m, "n")
	if m.form == nil {
		t.Fatal("n")
	}
	key(m, "q")
	if m.form.values["reference"] != "q" {
		t.Fatal("q literal")
	}
	key(m, "esc")
	if key(m, "r") == nil {
		t.Fatal("r")
	}
	for _, k := range []string{"1", "2", "3", "4", "5"} {
		key(m, k)
		if m.section != visualSections[int(k[0]-'1')] {
			t.Fatal(k)
		}
	}
}
