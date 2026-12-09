package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestDownConfirmationCannotRunAfterProjectDisappears(t *testing.T) {
	f := &fakeOperations{}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.section = docker.Compose
	r := docker.Resource{Kind: docker.Compose, Key: "demo-web", ID: "demo-web", Name: "demo-web", Target: "demo-web"}
	m.rows[docker.Compose] = []docker.Resource{r}
	m.pendingOp = &docker.Operation{Draft: docker.Draft{Kind: "compose.down", Resource: r}, Destructive: true, ConfirmName: "demo-web"}
	// OK does not require typing a project name; captured identity remains mandatory.
	m.rows[docker.Compose] = nil
	if m.submitOperation(true) != nil {
		t.Fatal("Down accepted disappeared project")
	}
}
