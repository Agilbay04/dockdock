package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposeEditorUIOrderedPreviewEditSave(t *testing.T) {
	d, p := editorFixture(t)
	other := filepath.Join(p.Directory, "override.yaml")
	os.WriteFile(other, []byte("services: {}\n"), 0600)
	p.Files = append(p.Files, other)
	d.Store.Register(context.Background(), p)
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	r := docker.Resource{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}
	m.rows[docker.Compose] = []docker.Resource{r}
	key(m, "e")
	if m.source == nil || !m.source.picker {
		t.Fatal("no file picker")
	}
	text := m.View().Content
	if strings.Index(text, "compose.yaml") > strings.Index(text, "override.yaml") {
		t.Fatal("file order changed")
	}
	key(m, "down")
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("no async preview")
	}
	m.Update(cmd())
	if m.source.doc.Path != other || !m.source.preview {
		t.Fatal("wrong source file")
	}
	key(m, "e")
	m.Update(tea.PasteMsg{Content: "# café 新\n"})
	if !strings.HasPrefix(m.source.text, "# café 新\n") || m.pending != nil {
		t.Fatal("paste/global shortcut leaked")
	}
	key(m, "d")
	key(m, "q")
	if m.pending != nil || m.source == nil {
		t.Fatal("typing triggered shortcut")
	}
	key(m, "backspace")
	key(m, "backspace")
	cmd = key(m, "ctrl+s")
	if cmd == nil {
		t.Fatal("Save absent")
	}
	m.Update(cmd())
	if m.source.dirty() || m.source.err != "" {
		t.Fatal("save failed", m.source.err)
	}
	b, _ := os.ReadFile(other)
	if !strings.HasPrefix(string(b), "# café 新\n") {
		t.Fatal("not saved")
	}
	key(m, "esc")
	if m.source != nil {
		t.Fatal("clean close failed")
	}
}

func TestComposeEditorUIDirtyCloseCancelAndConflict(t *testing.T) {
	d, p := editorFixture(t)
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
	key(m, "e")
	m.Update(key(m, "enter")())
	key(m, "e")
	key(m, "#")
	before := m.source.text
	key(m, "esc")
	if !m.source.discard {
		t.Fatal("no dirty prompt")
	}
	key(m, "enter")
	if m.source == nil || m.source.discard || m.source.text != before {
		t.Fatal("default Cancel lost text")
	}
	os.WriteFile(p.Files[0], []byte("services: {external: {}}\n"), 0640)
	cmd := key(m, "ctrl+s")
	m.Update(cmd())
	if m.source.text != before || !m.source.dirty() || m.source.err == "" {
		t.Fatal("failure lost dirty text")
	}
	key(m, "esc")
	key(m, "tab")
	key(m, "enter")
	if m.source != nil {
		t.Fatal("explicit discard failed")
	}
}
