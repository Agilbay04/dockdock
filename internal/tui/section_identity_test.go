package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestRenderedIdentityCannotCrossResourceSections(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	r := fixtureRows()[0]
	volume := r
	volume.Kind = docker.Volumes
	m.rows[docker.Volumes] = []docker.Resource{volume}
	if m.hasRenderedResource(r, docker.Volumes) {
		t.Fatal("stable key collision crossed resource types")
	}
}
