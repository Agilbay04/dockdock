package tui

import (
	"context"
	"os"
	"strings"
	"testing"

	"dockdock/internal/docker"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestComposeEditorPastePreservesContentOutsideLoneCarriageReturns(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{"LF", "services:\n  web: {}\n", "services:\n  web: {}\n"},
		{"CRLF", "services:\r\n  web: {}\r\n", "services:\r\n  web: {}\r\n"},
		{"mixed", "services:\r\n  web:\r    image: example/web:1\n", "services:\r\n  web:\n    image: example/web:1\n"},
		{"indentation and Unicode", "# café 新\rservices:\r\tweb: {}\r", "# café 新\nservices:\n\tweb: {}\n"},
		{"block scalar", "message: |\r  hello\r    indented\r\rnext: value\r", "message: |\n  hello\n    indented\n\nnext: value\n"},
		{"literal escape", `message: "hello\nworld\rnext"`, `message: "hello\nworld\rnext"`},
		{"no guessed formatting", "services: web: image: example/web:1", "services: web: image: example/web:1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
			m.source = &composeEditor{doc: &docker.ComposeDocument{}}
			m.Update(tea.PasteMsg{Content: tc.input})
			if m.source.text != tc.want || m.source.cursor != len([]rune(tc.want)) {
				t.Fatalf("paste changed content or misplaced cursor: text %q, cursor %d", m.source.text, m.source.cursor)
			}
		})
	}
}

func TestComposeEditorTerminalPasteWaitsForExplicitSave(t *testing.T) {
	d, p := editorFixture(t)
	before, err := os.ReadFile(p.Files[0])
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width, m.height, m.section = 160, 48, docker.Compose
	m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
	key(m, "e")
	m.Update(key(m, "enter")())
	key(m, "e")
	m.source.text, m.source.cursor = "", 0
	want := "services:\n  web:\n    image: example/web:1\n    command: [\"echo\", \"hello\"]\n"
	_, cmd := m.Update(tea.PasteMsg{Content: strings.ReplaceAll(want, "\n", "\r")})
	if cmd != nil {
		t.Fatal("paste must not schedule Save or any backend action")
	}
	untouched, err := os.ReadFile(p.Files[0])
	if err != nil || string(untouched) != string(before) {
		t.Fatal("paste wrote the source before explicit Save", err)
	}
	cmd = key(m, "ctrl+s")
	if cmd == nil {
		t.Fatal("explicit Save absent")
	}
	m.Update(cmd())
	saved, err := os.ReadFile(p.Files[0])
	if err != nil || string(saved) != want || m.source.err != "" || m.source.dirty() {
		t.Fatalf("Save lost pasted newlines/indentation: bytes %q, read error %v, editor error %q", saved, err, m.source.err)
	}
}

func TestComposeEditorTerminalPasteCarriageReturns(t *testing.T) {
	want := "services:\n  demo-web:\n    image: example/web:1\n    restart: always\n    volumes:\n      - demo-data:/data\n"
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width, m.height = 160, 48
	m.source = &composeEditor{doc: &docker.ComposeDocument{New: true}, project: docker.ComposeProject{Name: "demo-stack"}}
	m.Update(tea.PasteMsg{Content: strings.ReplaceAll(want, "\n", "\r")})
	if m.source.text != want {
		t.Errorf("terminal paste must retain logical line breaks and indentation: got %q, want %q", m.source.text, want)
	}
	view := strings.Split(ansi.Strip(m.View().Content), "\n")
	for _, key := range []string{"services:", "demo-web:", "image:", "restart:", "volumes:"} {
		matches := 0
		for _, line := range view {
			if strings.Contains(line, key) {
				matches++
				for _, other := range []string{"services:", "demo-web:", "image:", "restart:", "volumes:"} {
					if key != other && strings.Contains(line, other) {
						t.Fatalf("distinct YAML lines collapsed onto one rendered row: %q", line)
					}
				}
			}
		}
		if matches != 1 {
			t.Fatalf("expected one visible row for %s, got %d", key, matches)
		}
	}
}
