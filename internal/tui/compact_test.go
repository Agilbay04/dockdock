package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestCompactDashboardKeepsAllSidebarTargetsVisible(t *testing.T) {
	for _, height := range []int{22, 23, 24, 28, 40} {
		m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
		m.width, m.height = 80, height
		for _, section := range []docker.Section{docker.Containers, docker.Compose, docker.Images, docker.Volumes, docker.Networks} {
			click := renderedClick(t, m.View(), section.String())
			if click == nil {
				t.Fatalf("height %d: sidebar control hidden: %s", height, section)
			}
			m.Update(click())
			if m.section != section {
				t.Fatalf("height %d: sidebar collision: want %s, got %s", height, section, m.section)
			}
		}
	}
}
