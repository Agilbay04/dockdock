package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestDashboardDisplayVersion(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	defer m.Close()
	m.width, m.height = 100, 30
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "dockdock v1.0.1") || strings.Contains(text, "dockdock vv") {
		t.Fatalf("dashboard lacks single-prefixed display version: %s", text)
	}
}
