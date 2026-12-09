package tui

import (
	"context"
	"os"
	"strings"
	"testing"

	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

func TestUnregisterComposeStaleHitsApprovalAndInputOwnership(t *testing.T) {
	for _, mode := range []string{"stale-toolbar", "stale-review", "stale-registry", "narrow", "old-confirm"} {
		t.Run(mode, func(t *testing.T) {
			d, p := editorFixture(t)
			ctx := context.Background()
			m := NewModel(ctx, d, "fixture", d.Endpoint.Identity())
			m.width = 144
			m.height = 42
			m.section = docker.Compose
			r := docker.Resource{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}
			m.rows[docker.Compose] = []docker.Resource{r}
			stale := renderedClick(t, m.View(), "[ Unregister ]")()
			changed := p
			changed.Directory += "-changed"
			different := r
			different.Project = &changed
			if mode == "stale-toolbar" {
				m.rows[docker.Compose] = []docker.Resource{different}
				_, c := m.Update(stale)
				if c != nil || m.pendingOp != nil {
					t.Fatal("stale toolbar retargeted")
				}
				return
			}
			c := key(m, "delete")
			m.Update(c())
			confirm := renderedClick(t, m.View(), "[ OK ]")()
			before, _ := os.ReadFile(d.Store.Path)
			switch mode {
			case "stale-review":
				m.rows[docker.Compose] = []docker.Resource{different}
			case "stale-registry":
				if err := d.Store.Register(ctx, changed); err != nil {
					t.Fatal(err)
				}
				before, _ = os.ReadFile(d.Store.Path)
			case "narrow":
				m.width = 50
				m.height = 12
			case "old-confirm":
				key(m, "esc")
				m.View()
				c = key(m, "d")
				m.Update(c())
			}
			_, c = m.Update(confirm)
			if mode == "stale-registry" {
				if c == nil {
					t.Fatal("fixture did not reach backend")
				}
				m.Update(c())
				if !strings.Contains(m.status, "changed") {
					t.Fatal("stale registry ignored", m.status)
				}
			} else if c != nil {
				t.Fatal("stale/hidden confirmation executed")
			}
			after, _ := os.ReadFile(d.Store.Path)
			if string(after) != string(before) {
				t.Fatal("rejected action wrote registry")
			}
		})
	}
	d, p := editorFixture(t)
	m := NewModel(context.Background(), d, "fixture", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	key(m, "2")
	if m.section != docker.Compose {
		t.Fatal("numeric Compose shortcut wrong")
	}
	m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
	key(m, "/")
	key(m, "d")
	if !m.filtering || m.filter[docker.Compose] != "d" || m.pendingOp != nil {
		t.Fatal("d escaped search")
	}
	key(m, "esc")
	key(m, "A")
	key(m, "d")
	if m.form == nil || m.form.values["name"] != "d" || m.pendingOp != nil {
		t.Fatal("d escaped form")
	}
	key(m, "esc")
	if !strings.Contains(m.helpText(), "Unregister") || !strings.Contains(actionBar(docker.Compose), "d Unregister") {
		t.Fatal("central shortcut help inconsistent")
	}
}

func TestUnregisterComposeKeyboardAndMouseReviewCancelApprove(t *testing.T) {
	for _, input := range []string{"d", "delete", "button", "menu"} {
		t.Run(input, func(t *testing.T) {
			d, p := editorFixture(t)
			m := NewModel(context.Background(), d, "fixture", d.Endpoint.Identity())
			m.width = 144
			m.height = 42
			m.section = docker.Compose
			m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
			before, _ := os.ReadFile(d.Store.Path)
			// Mouse returns an asynchronous prepare command through Update.
			if input == "button" || input == "menu" {
				if input == "menu" {
					key(m, "a")
				}
				_, c := m.Update(renderedClick(t, m.View(), "[ Unregister ]")())
				if c == nil {
					t.Fatal("mouse Unregister missing")
				}
				m.Update(c())
			} else {
				m.View()
				c := key(m, input)
				if c == nil {
					t.Fatal("Unregister shortcut missing")
				}
				m.Update(c())
			}
			if m.pendingOp == nil || m.pendingOp.Draft.Kind != "compose.unregister" || m.confirmOK {
				t.Fatal("Unregister must review and default Cancel")
			}
			text := ansi.Strip(m.View().Content)
			if m.pendingOp.Project.Directory != p.Directory {
				t.Fatal("captured directory changed")
			}
			for _, want := range []string{p.Name, "Directory:", "metadata only", "volumes", "Cancel"} {
				if !strings.Contains(text, want) {
					t.Fatal("missing review detail", want)
				}
			}
			key(m, "enter")
			after, _ := os.ReadFile(d.Store.Path)
			if string(before) != string(after) {
				t.Fatal("Cancel changed registry")
			}
			m.View()
			c := key(m, "d")
			if c == nil {
				t.Fatal("reopen missing")
			}
			m.Update(c())
			key(m, "tab")
			c = key(m, "enter")
			if c == nil {
				t.Fatal("approval missing")
			}
			if key(m, "enter") != nil {
				t.Fatal("double approval emitted command")
			}
			m.Update(c())
			rows, err := d.Store.Read()
			if err != nil || len(rows) != 0 {
				t.Fatal("binding not removed", rows, err)
			}
			if _, err = os.Stat(p.Files[0]); err != nil {
				t.Fatal("source removed")
			}
		})
	}
}
