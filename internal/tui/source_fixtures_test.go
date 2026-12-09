package tui

import (
	"context"
	"dockdock/internal/docker"
	"os"
	"path/filepath"
	"testing"
)

func editorFixture(t *testing.T) (docker.Docker, docker.ComposeProject) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(path, []byte("services:\n  web:\n    image: example:test\n"), 0640); err != nil {
		t.Fatal(err)
	}
	d := docker.Docker{Endpoint: docker.Endpoint{Host: "unix:///example.test"}, Store: &docker.Registry{Path: filepath.Join(dir, "projects.json")}}
	p := docker.ComposeProject{Name: "demo", Directory: dir, Files: []string{path}, Endpoint: d.Endpoint.Identity(), Registered: true}
	if err := d.Store.Register(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return d, p
}
