package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestComposeEditorMouseSaveCancelAndStaleEvents(t *testing.T) {
	d, p := editorFixture(t)
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, ID: p.Name, Key: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
	m.Update(renderedClick(t, m.View(), "[ Source ]")())
	_, load := m.Update(renderedClick(t, m.View(), "[ Preview ]")())
	m.Update(load())
	m.Update(renderedClick(t, m.View(), "[ Edit ]")())
	m.Update(tea.PasteMsg{Content: "# 新\n"})
	saveClick := renderedClick(t, m.View(), "[ Save ]")
	_, save := m.Update(saveClick())
	if save == nil {
		t.Fatal("missing mouse Save")
	}
	if _, dup := m.Update(saveClick()); dup != nil {
		t.Fatal("double save")
	}
	m.Update(save())
	m.Update(renderedClick(t, m.View(), "[ Cancel ]")())
	if m.source != nil {
		t.Fatal("clean mouse close")
	}
	key(m, "e")
	load = key(m, "enter")
	key(m, "esc")
	m.Update(load())
	if m.source != nil {
		t.Fatal("late file read reopened editor")
	}
}

func TestComposeEditorPasteAndLineEndPreserveGraphemeBoundaries(t *testing.T) {
	t.Run("paste joins adjacent grapheme", func(t *testing.T) {
		m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
		m.width, m.height = 144, 42
		text := "💻"
		m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}}
		m.Update(tea.PasteMsg{Content: "👩\u200d"})
		if m.source.cursor != len([]rune(m.source.text)) {
			t.Fatalf("cursor %d inside joined grapheme %q", m.source.cursor, m.source.text)
		}
		physical(m, tea.KeyDelete, 0)
		if m.source.text == "👩\u200d" {
			t.Fatal("Delete left a dangling ZWJ prefix")
		}
	})
	t.Run("End and Backspace preserve CRLF", func(t *testing.T) {
		m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
		m.width, m.height = 144, 42
		text := "services: {}\r\n"
		m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}}
		physical(m, tea.KeyEnd, 0)
		physical(m, tea.KeyBackspace, 0)
		if m.source.text == "services: {}\n" {
			t.Fatal("End/Backspace split the CRLF grapheme")
		}
	})
}

func TestComposeEditorDeleteAtEndRemovesWholeCRLF(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width, m.height = 144, 42
	text := "services: {}\r\n"
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}}
	physical(m, tea.KeyEnd, 0)
	physical(m, tea.KeyDelete, 0)
	if m.source.text != "services: {}" {
		t.Fatalf("Delete split or retained CRLF: %q", m.source.text)
	}
}

func TestComposeEditorVerticalNavigationAcrossCRLF(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width, m.height = 144, 42
	text := "ab\r\nxyz\r\n"
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}, cursor: 1}
	physical(m, tea.KeyDown, 0)
	want := len([]rune("ab\r\n")) + 1
	if m.source.cursor != want {
		t.Fatalf("Down stayed on previous CRLF line: got %d, want %d", m.source.cursor, want)
	}
	physical(m, tea.KeyUp, 0)
	if m.source.cursor != 1 {
		t.Fatalf("Up lost the original column: %d", m.source.cursor)
	}
}

func TestComposeEditorDeletionJoiningGraphemes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cursor int
		code   rune
	}{{"delete", 1, tea.KeyDelete}, {"backspace", 2, tea.KeyBackspace}} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
			m.width, m.height = 144, 42
			text := "🇺x🇸"
			m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}, cursor: tc.cursor}
			physical(m, tc.code, 0)
			if m.source.text != "🇺🇸" {
				t.Fatalf("unexpected deletion result: %q", m.source.text)
			}
			if m.source.cursor != 0 && m.source.cursor != len([]rune(m.source.text)) {
				t.Fatalf("cursor %d inside merged flag grapheme", m.source.cursor)
			}
		})
	}
}

func TestComposeEditorGraphemeNavigation(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width = 144
	m.height = 42
	text := "1️⃣ café\n新"
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}, cursor: 0}
	physical(m, tea.KeyRight, 0)
	if m.source.cursor != 3 {
		t.Fatal("split keycap")
	}
	physical(m, tea.KeyBackspace, 0)
	if !strings.HasPrefix(m.source.text, " café") {
		t.Fatal("split deletion", m.source.text)
	}
	physical(m, tea.KeyEnd, tea.ModCtrl)
	physical(m, tea.KeyHome, 0)
	key(m, "d")
	if !strings.Contains(m.source.text, "d新") || m.pending != nil {
		t.Fatal("editor focus leaked")
	}
	physical(m, tea.KeyUp, 0)
	physical(m, tea.KeyEnd, 0)
	physical(m, tea.KeyEnter, 0)
	if !strings.Contains(m.source.text, "café\n\nd新") {
		t.Fatal(m.source.text)
	}
}

func TestActionMenuKeepsFocusedActionVisible(t *testing.T) {
	m := NewModel(context.Background(), &fakeOperations{}, "default", "endpoint")
	m.width = 100
	m.height = 22
	m.rows[docker.Containers] = fixtureRows()
	key(m, "a")
	items := specs(docker.Containers)
	for range len(items) - 1 {
		key(m, "down")
	}
	// Exec needs a running container; retain the focused-row visibility/click assertion.
	m.rows[docker.Containers][0].State = "running"
	// Last action must not overlap the Cancel button or extend outside the menu.
	click := renderedClick(t, m.View(), "[ Exec / Shell ]")
	m.Update(click())
	if m.form == nil || m.form.spec.kind != "container.exec" {
		t.Fatal("focused menu item not clickable")
	}
}
