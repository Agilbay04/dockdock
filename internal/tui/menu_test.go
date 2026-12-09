package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestDashboardExposesExistingOnlyLifecycleControls(t *testing.T) {
	f := &fakeOperations{}
	f.rows = fixtureRows()
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.Update(m.refresh(docker.Containers)())
	m.Update(renderedClick(t, m.View(), "Actions")())
	for _, label := range []string{"Start container", "Stop container", "Restart container", "Remove container", "Stats", "Pause", "Unpause", "Rename", "Exec / Shell"} {
		if renderedClick(t, m.View(), label) == nil {
			t.Fatal("menu item not clickable", label)
		}
	}
	key(m, "esc")
	m.Update(renderedClick(t, m.View(), "Compose")())
	if m.section != docker.Compose {
		t.Fatal("Compose sidebar missing")
	}
	key(m, "n")
	if m.form == nil || m.form.spec.kind != "compose.create" {
		t.Fatal("Compose n must open explicit Create Compose form under updated policy")
	}
}
