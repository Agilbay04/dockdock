package tui

import (
	"context"
	"dockdock/internal/docker"
	"fmt"
	"strings"
	"testing"
)

func TestRefreshRecoveryClearsStaleDaemonError(t *testing.T) {
	f := &fakeBackend{rows: fixtureRows()}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.refresh(docker.Containers)
	m.Update(refreshMsg{endpoint: m.endpoint, section: docker.Containers, generation: 1, err: fmt.Errorf("daemon unavailable")})
	if !strings.Contains(m.View().Content, "daemon unavailable") {
		t.Fatal("missing visible error")
	}
	m.Update(m.refresh(docker.Containers)())
	if strings.Contains(m.View().Content, "daemon unavailable") {
		t.Fatal("recovered daemon still reported unavailable")
	}
}
