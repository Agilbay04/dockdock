package tui

import (
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestCancelJobInvalidatesLatePreparation(t *testing.T) {
	f := &fakeOperations{}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.section = docker.Volumes
	prepare := m.prepareDraft(docker.Draft{Kind: "volume.create", Values: map[string]string{"name": "demo-web"}, Endpoint: m.endpoint})
	m.Update(renderedClick(t, m.View(), "Cancel job")())
	m.Update(prepare())
	if m.busy || m.pendingOp != nil {
		t.Fatal("cancelled preparation reopened confirmation")
	}
}
