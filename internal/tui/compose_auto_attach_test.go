package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

func TestComposeAttachDirectorySSHReviewCancelApproveAndRoute(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX SSH shim")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("server Python fixture unavailable")
	}
	dir, bin := t.TempDir(), t.TempDir()
	for _, f := range []string{"override.yml", "compose.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("services: {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	shim := `#!/bin/sh
case "$*" in *"-- ops@lab.example.test "*) ;; *) exit 91 ;; esac
for cmd do :; done
case "$cmd" in
  "'python3' '-I' '-S' '-c' "*) exec /bin/sh -c "$cmd" ;;
  *"'-f' '"*"/override.yml' '-f' '"*"/compose.yaml' 'ps' '--all' '--format' 'json'") printf '%s\n' '[]' ;;
  *) exit 92 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(shim), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runner := composeEntryContextRunner{&composeRunner{compose: "[]"}}
	ctx := context.Background()
	ep, err := docker.ResolveEndpoint(ctx, runner, "lab", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := docker.Docker{Exec: runner, Endpoint: ep, Store: &docker.Registry{Path: filepath.Join(t.TempDir(), "projects.json")}}
	m := NewModel(ctx, d, "lab", ep.Identity())
	t.Cleanup(m.Close)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m.section = docker.Compose
	open := func(mouse bool) {
		if mouse {
			clickComposeEntry(t, m, "[ Attach directory ]")
		} else {
			key(m, "A")
		}
		if m.form == nil {
			t.Fatal("Attach directory form missing", m.status)
		}
		if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Existing server directory") || strings.Contains(view, "Local files only") {
			t.Fatal("Attach did not announce server path entry")
		}
		m.form.values["name"] = "app"
		m.form.values["directory"] = dir
		m.form.values["files"] = `["override.yml","compose.yaml"]`
		m.form.focus = len(m.form.spec.fields)
		cmd := key(m, "enter")
		if cmd == nil {
			t.Fatal("Review did not launch")
		}
		m.Update(cmd())
		if m.pendingOp == nil || m.confirmOK {
			t.Fatal("server review missing or did not default Cancel", m.status)
		}
		view := ansi.Strip(m.View().Content)
		for _, text := range []string{"SSH server: ops@lab.example.test:2222 (lab)", "Project: app", "Server directory:", "override.yml", "compose.yaml", "Private metadata only", "Focused: Cancel"} {
			if !strings.Contains(view, text) {
				t.Fatalf("missing %q from review", text)
			}
		}
	}
	open(true)
	if cmd := key(m, "enter"); cmd != nil {
		t.Fatal("default Cancel dispatched execution")
	}
	if _, err := os.Stat(d.Store.Path); !os.IsNotExist(err) {
		t.Fatal("Cancel wrote metadata", err)
	}
	open(false)
	key(m, "tab")
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("OK did not dispatch")
	}
	m.Update(cmd())
	rows, err := d.List(ctx, docker.Compose)
	if err != nil || len(rows) != 1 {
		t.Fatalf("registered row missing from refresh: %+v %v", rows, err)
	}
	// Use the exact backend row: source/action candidates must not classify all
	// registered projects as local associations.
	m.rows[docker.Compose] = rows
	m.selected[docker.Compose] = rows[0].Key
	key(m, "esc") // close metadata operation's output pane
	key(m, "p")
	if m.remote == nil || m.remote.verb != "ps" || m.remote.confirmOK {
		t.Fatal("registered server source did not reach on-server Ps review", m.status)
	}
	key(m, "tab")
	cmd = key(m, "enter")
	if cmd == nil {
		t.Fatal("missing remote Ps execution")
	}
	msg := cmd().(remoteComposeMsg)
	if msg.err != nil || msg.output != "No service containers" {
		t.Fatalf("remote Ps failed: %+v", msg)
	}
	m.Update(msg)
	key(m, "esc") // close Ps output
	key(m, "e")
	if m.remote == nil || m.remote.project.SourceScope != docker.ComposeSourceServer {
		t.Fatal("Source did not open Remote Compose", m.status)
	}
	m.remoteComposeAction("remote-edit")
	if m.source == nil || !m.source.remote {
		t.Fatal("Remote Compose did not open the remote file picker", m.status)
	}
}

func TestComposeAttachDirectoryDoesNotOpenLocalFormForHostOverrides(t *testing.T) {
	for _, host := range []string{"ssh://ops@lab.example.test:2222", "tcp://lab.example.test:2376"} {
		d := docker.Docker{Endpoint: docker.Endpoint{Host: host}}
		m := NewModel(context.Background(), d, "fixture", d.Endpoint.Identity())
		m.section = docker.Compose
		key(m, "A")
		if m.form != nil || !strings.Contains(m.status, "named SSH Docker context") {
			t.Fatalf("%s opened a form or lacks diagnostic: %q", host, m.status)
		}
		m.Close()
	}
}
