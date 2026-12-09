package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestMouseRejectsChangedComposeSourceMetadata(t *testing.T) {
	f := &fakeBackend{}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.section = docker.Compose
	p := &docker.ComposeProject{Name: "demo-web", Directory: "/example.test/one", Files: []string{"/example.test/one/compose.yaml"}, Endpoint: "endpoint"}
	old := docker.Resource{Kind: docker.Compose, Key: "demo-web", ID: "demo-web", Name: "demo-web", Target: "demo-web", Project: p}
	p2 := *p
	p2.Directory = "/example.test/two"
	current := old
	current.Project = &p2
	m.rows[docker.Compose] = []docker.Resource{current}
	if m.hasRenderedResource(old, docker.Compose) {
		t.Fatal("stale project source accepted as same rendered target")
	}
}
