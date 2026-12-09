package tui

import (
	"context"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestSelectedPanelShowsLongIDPrefixRatherThanBlank(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width, m.height = 144, 42
	id := strings.Repeat("a", 64)
	m.rows[docker.Containers] = []docker.Resource{{Kind: docker.Containers, Key: id, ID: id, Name: "demo-web", Target: id, State: "running"}}
	if !strings.Contains(ansi.Strip(m.View().Content), id[:12]) {
		t.Fatal("long resource identity disappeared from selected panel")
	}
}
