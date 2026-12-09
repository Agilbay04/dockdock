package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"testing"
)

func TestEditorVerticalMotionDoesNotSplitGraphemes(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width = 144
	m.height = 42
	text := "a\n1️⃣x"
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}, cursor: 1}
	physical(m, tea.KeyDown, 0)
	if m.source.cursor != 2 && m.source.cursor != 5 {
		t.Fatal("vertical cursor split keycap", m.source.cursor)
	}
	physical(m, tea.KeyDelete, 0)
	if m.source.text != "a\nx" && m.source.text != "a\n1️⃣" {
		t.Fatal("vertical+delete corrupted grapheme", m.source.text)
	}
}
