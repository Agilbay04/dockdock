package tui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestRemoteEditorEveryScreenNamesServerAndRemoteMode(t *testing.T) {
	for _, size := range [][2]int{{76, 22}, {80, 24}, {76, 25}} {
		b, r := remoteComposeFixture()
		m := remoteComposeModel(b, r)
		defer m.Close()
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		key(m, "e")
		m.Update(renderedClick(t, m.View(), "[ Edit remote ]")())
		check := func(stage string) {
			t.Helper()
			text := ansi.Strip(m.View().Content)
			for _, want := range []string{"REMOTE", "server lab", "/srv/app/docker-compose.yml"} {
				if !strings.Contains(text, want) {
					t.Fatalf("%s missing %q at %v:\n%s", stage, want, size, text)
				}
			}
			for _, forbidden := range []string{"Ordered local files", "remote files are not copied", "Reading bounded local", "Saving local file", "Saved explicit local"} {
				if strings.Contains(text, forbidden) {
					t.Fatalf("%s incorrectly local: %s", stage, text)
				}
			}
		}
		check("picker")
		cmd := key(m, "enter")
		check("loading")
		m.Update(cmd())
		check("preview")
		key(m, "e")
		m.Update(tea.PasteMsg{Content: "# change\n"})
		check("dirty")
		cmd = key(m, "ctrl+s")
		check("saving")
		m.Update(cmd())
		check("saved")
		if !strings.Contains(m.status, "server lab") || !strings.Contains(m.status, "/srv/app/docker-compose.yml") || strings.Contains(m.status, "Up ran") {
			t.Fatal("save summary lacks captured server/path", m.status)
		}
		m.Update(tea.PasteMsg{Content: "# more\n"})
		b.err = errors.New("unavailable")
		cmd = key(m, "ctrl+s")
		m.Update(cmd())
		check("error")
		key(m, "esc")
		check("discard")
	}
}
func TestRemoteEditorRejectsWrongServerOrDocument(t *testing.T) {
	for _, change := range []string{"server", "endpoint", "path", "project", "nil"} {
		t.Run(change, func(t *testing.T) {
			b, r := remoteComposeFixture()
			m := remoteComposeModel(b, r)
			defer m.Close()
			key(m, "e")
			m.Update(renderedClick(t, m.View(), "[ Edit remote ]")())
			result := key(m, "enter")().(sourceMsg)
			switch change {
			case "server":
				b.active.Identity = "new-server"
			case "endpoint":
				m.endpoint = "new-endpoint"
			case "path":
				result.doc.Path = "/srv/other/compose.yml"
			case "project":
				result.doc.Project.Name = "other"
			case "nil":
				result.doc = nil
			}
			m.Update(result)
			if m.source.doc != nil || m.source.err == "" {
				t.Fatal("accepted stale/mismatched remote document", m.source)
			}
			if strings.Contains(m.status, "Saved") {
				t.Fatal("reported save for rejected result")
			}
		})
	}
}
func TestRemoteEditorRefusesDispatchAfterServerChange(t *testing.T) {
	for _, action := range []string{"open", "save"} {
		t.Run(action, func(t *testing.T) {
			b, r := remoteComposeFixture()
			m := remoteComposeModel(b, r)
			defer m.Close()
			key(m, "e")
			m.Update(renderedClick(t, m.View(), "[ Edit remote ]")())
			if action == "save" {
				m.Update(key(m, "enter")())
				key(m, "e")
				m.Update(tea.PasteMsg{Content: "# change\n"})
			}
			b.active.Identity = "other-server"
			var cmd tea.Cmd
			if action == "open" {
				cmd = key(m, "enter")
			} else {
				cmd = key(m, "ctrl+s")
			}
			if cmd != nil {
				t.Fatal("dispatched remote file operation after server changed")
			}
			if m.source.err == "" {
				t.Fatal("missing server-change warning")
			}
		})
	}
}
func TestRemoteEditorRejectsResultFromDifferentSourceMode(t *testing.T) {
	b, r := remoteComposeFixture()
	m := remoteComposeModel(b, r)
	defer m.Close()
	key(m, "e")
	m.Update(renderedClick(t, m.View(), "[ Edit remote ]")())
	result := key(m, "enter")()
	// Even a generation-preserving mode change cannot reinterpret remote bytes
	// as a local document (and must not route a subsequent Save locally).
	m.source.remote = false
	m.Update(result)
	if m.source.doc != nil || m.source.err == "" {
		t.Fatal("remote result accepted as a local source document")
	}
}
