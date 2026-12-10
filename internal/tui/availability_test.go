package tui

import (
	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestAvailabilityContainerStartVertical(t *testing.T) {
	for _, state := range []string{"running", "paused", "restarting", "unknown"} {
		t.Run(state, func(t *testing.T) {
			m := uxModel()
			m.rows[docker.Containers][0].State = state
			r := m.current()
			m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
			if m.pending != nil {
				t.Fatal("invalid physical start key opened confirmation")
			}
			m.ask("start")
			if m.pending != nil {
				t.Fatal("direct ask bypassed availability")
			}
			m.mouseClick(hitRegion{id: "action:start", resource: r, section: m.section, token: m.modalID})
			if m.pending != nil {
				t.Fatal("click bypassed availability")
			}
			if strings.Contains(ansi.Strip(m.View().Content), "s start") {
				t.Fatal("footer advertises invalid start")
			}
			m.menu = true
			text := ansi.Strip(m.View().Content)
			if !strings.Contains(text, "Start container") || !strings.Contains(text, "requires") {
				t.Fatal("disabled menu needs human reason", text)
			}
		})
	}
}
func TestAvailabilityContainerLifecycleMatrix(t *testing.T) {
	states := []string{"running", "exited", "paused", "created", "restarting", "dead", "unknown", "removing", ""}
	for _, state := range states {
		for _, kind := range []string{"legacy:start", "legacy:stop", "legacy:restart", "legacy:remove", "container.pause", "container.unpause", "container.exec", "view:stats", "view:logs", "container.rename", "view:detail"} {
			t.Run(state+"/"+kind, func(t *testing.T) {
				m := uxModel()
				m.rows[docker.Containers][0].State = state
				r := m.current()
				allowed := false
				switch kind {
				case "legacy:start", "legacy:remove":
					allowed = state == "created" || state == "exited" || state == "dead"
				case "container.unpause":
					allowed = state == "paused"
				case "legacy:stop", "legacy:restart", "container.pause", "container.exec", "view:stats":
					allowed = state == "running"
				case "view:logs", "container.rename", "view:detail":
					allowed = true
				}
				reason := m.actionAvailability(kind, r)
				if (reason == "") != allowed {
					t.Fatalf("availability=%q allowed=%v", reason, allowed)
				}
				if !allowed {
					for _, spec := range specs(m.section) {
						if spec.kind == kind {
							if cmd := m.openOperation(spec, r); cmd != nil || m.pending != nil || m.form != nil || m.pane.mode != "" {
								t.Fatal("disabled action opened")
							}
						}
					}
				}
			})
		}
	}
}
func TestAvailabilityRejectsRefreshAndBusySubmission(t *testing.T) {
	t.Run("stale rendered state", func(t *testing.T) {
		m := uxModel()
		r := m.current()
		m.rows[m.section][0].State = "running"
		if m.actionAvailability("legacy:start", r) == "" {
			t.Fatal("stale rendered state allowed")
		}
	})
	t.Run("confirmation state changed", func(t *testing.T) {
		m := uxModel()
		m.ask("start")
		m.rows[m.section][0].State = "running"
		m.confirmOK = true
		if key(m, "enter") != nil || m.busy {
			t.Fatal("state change bypassed confirmation")
		}
	})
	t.Run("confirmation duplicate", func(t *testing.T) {
		m := uxModel()
		m.ask("start")
		m.busy = true
		m.confirmOK = true
		if key(m, "enter") != nil {
			t.Fatal("busy confirmation submitted")
		}
	})
	t.Run("prepare duplicate", func(t *testing.T) {
		m := uxModel()
		m.backend = &fakeOperations{}
		m.busy = true
		if m.prepareDraft(docker.Draft{Kind: "container.rename", Resource: m.current(), Endpoint: m.endpoint}) != nil {
			t.Fatal("busy prepare submitted")
		}
	})
	t.Run("pending operation state changed", func(t *testing.T) {
		m := uxModel()
		m.backend = &fakeOperations{}
		m.pendingOp = &docker.Operation{Draft: docker.Draft{Kind: "container.pause", Resource: m.current(), Endpoint: m.endpoint}}
		m.rows[m.section][0].State = "running"
		if m.submitOperation(false) != nil {
			t.Fatal("stale operation submitted")
		}
	})
}
func TestAvailabilityComposeVertical(t *testing.T) {
	for _, tc := range []struct {
		state                        string
		existing, running, startable bool
	}{
		{"running(2)", true, true, false}, {"exited(2)", true, false, true}, {"stopped", true, false, true},
		{"running(1), exited(1)", true, true, true}, {"discovered", true, false, true},
		{"paused(1)", true, false, false}, {"restarting(1)", true, false, false},
		{"registered", false, false, false}, {"local-only", false, false, false}, {"unknown", false, false, false},
	} {
		t.Run(tc.state, func(t *testing.T) {
			m := uxModel()
			m.backend = &fakeOperations{}
			m.section = docker.Compose
			r := docker.Resource{Kind: docker.Compose, Key: "demo", ID: "demo", Name: "demo", Target: "demo", State: tc.state, Project: &docker.ComposeProject{Name: "demo", Directory: "/demo", Files: []string{"/demo/compose.yaml"}, Endpoint: m.endpoint}}
			m.rows[m.section] = []docker.Resource{r}
			for _, spec := range specs(m.section) {
				allowed := true
				switch spec.kind {
				case "compose.unregister":
					allowed = false
				case "compose.down":
					allowed = tc.existing
				case "compose.start":
					allowed = tc.startable
				case "compose.stop", "compose.restart", "compose.exec":
					allowed = tc.running
				}
				if got := m.actionAvailability(spec.kind, r); (got == "") != allowed {
					t.Errorf("%s=%q allowed=%v", spec.kind, got, allowed)
				}
				if !allowed {
					if cmd := m.openOperation(spec, r); cmd != nil || m.form != nil || m.preparing {
						t.Fatalf("%s opened disabled operation", spec.kind)
					}
				}
			}
			key(m, "x")
			if tc.running {
				if m.form == nil || m.form.spec.kind != "compose.exec" {
					t.Fatal("known running project must retain Exec service input")
				}
			} else if m.form != nil || m.status == "" {
				t.Fatal("non-running project opened Exec or omitted reason", m.status)
			}
			r.Project.Registered = true
			if got := m.actionAvailability("compose.unregister", r); got != "" {
				t.Fatal("registered project cannot unregister", got)
			}
		})
	}
}
func TestAvailabilityOtherResourceMenus(t *testing.T) {
	for _, section := range []docker.Section{docker.Images, docker.Volumes, docker.Networks} {
		t.Run(section.String(), func(t *testing.T) {
			m := uxModel()
			m.section = section
			for _, spec := range specs(section) {
				got := m.actionAvailability(spec.kind, docker.Resource{})
				if (got == "") == spec.target {
					t.Fatalf("missing target %s=%q", spec.kind, got)
				}
				m.busy = true
				if m.actionAvailability(spec.kind, docker.Resource{}) == "" {
					t.Fatalf("busy %s allowed", spec.kind)
				}
				m.busy = false
			}
			r := docker.Resource{Kind: section, Key: "demo", ID: "demo", Name: "demo", Target: "demo"}
			m.rows[section] = []docker.Resource{r}
			for _, spec := range specs(section) {
				if reason := m.actionAvailability(spec.kind, r); reason != "" {
					t.Fatalf("normal %s blocked: %s", spec.kind, reason)
				}
			}
			wrong := r
			wrong.Kind = docker.Containers
			if m.actionAvailability("legacy:remove", wrong) == "" {
				t.Fatal("wrong section allowed")
			}
			if section == docker.Networks {
				for _, name := range []string{"bridge", "host", "none"} {
					r.Name = name
					m.rows[section] = []docker.Resource{r}
					if m.actionAvailability("legacy:remove", r) == "" {
						t.Fatal("built-in removal enabled", name)
					}
					// Connection membership isn't retained: accept user input and let
					// existing backend preflight resolve the exact container/membership.
					if m.actionAvailability("network.connect", r) != "" || m.actionAvailability("network.disconnect", r) != "" {
						t.Fatal("connection input blocked without evidence")
					}
				}
			}
		})
	}
}
func TestAvailabilityDisabledMenuFitsAndClicks(t *testing.T) {
	m := uxModel()
	m.width = 76
	m.height = 22
	m.section = docker.Compose
	m.menu = true
	m.menuIndex = len(specs(m.section)) - 1
	r := docker.Resource{Kind: docker.Compose, Key: "demo", ID: "demo", Name: "demo", Target: "demo", State: "stopped", Project: &docker.ComposeProject{Name: "demo", Registered: true}}
	m.rows[m.section] = []docker.Resource{r}
	c := newCanvas(m.width, m.height)
	m.drawMenu(c)
	var last, cancel *hitRegion
	for i := range c.hits {
		h := &c.hits[i]
		if h.id == "op:compose.exec" {
			last = h
		}
		if h.id == "menu-cancel" {
			cancel = h
		}
		if strings.HasPrefix(h.id, "op:") && (h.x+h.w > m.width-3 || h.y >= m.height-4) {
			t.Fatalf("menu action escapes modal: %+v", h)
		}
	}
	if last == nil || cancel == nil || last.y >= cancel.y {
		t.Fatal("focused disabled action missing or overlaps Cancel")
	}
	if last.disabled == "" {
		t.Fatal("missing target enabled")
	}
	m.mouseClick(*last)
	if m.form != nil || m.pendingOp != nil || m.status == "" {
		t.Fatal("disabled click opened action or omitted reason")
	}
}
func TestAvailabilityStaleViewClickAndWrongSection(t *testing.T) {
	m := uxModel()
	r := m.current()
	m.rows[m.section][0].Name = "renamed"
	if cmd := m.mouseClick(hitRegion{id: "view:logs", resource: r, section: m.section, token: m.modalID}); cmd != nil || m.pane.mode != "" {
		t.Fatal("stale view click opened pane")
	}
	m = uxModel()
	r = m.current()
	m.section = docker.Images
	if cmd := m.openOperation(operationSpec{kind: "container.exec", section: docker.Containers, target: true}, r); cmd != nil || m.form != nil {
		t.Fatal("wrong section opened form")
	}
}
func TestAvailabilityCompleteIdentityAndEndpoint(t *testing.T) {
	for _, field := range []string{"Key", "ID", "Name", "Target"} {
		t.Run(field, func(t *testing.T) {
			m := uxModel()
			r := m.current()
			switch field {
			case "Key":
				r.Key = ""
			case "ID":
				r.ID = ""
			case "Name":
				r.Name = ""
			case "Target":
				r.Target = ""
			}
			m.rows[m.section] = []docker.Resource{r}
			if m.actionAvailability("container.rename", r) == "" {
				t.Fatal("incomplete identity allowed")
			}
		})
	}
	m := uxModel()
	m.section = docker.Compose
	r := docker.Resource{Kind: docker.Compose, Key: "demo", ID: "demo", Name: "demo", Target: "demo", Project: &docker.ComposeProject{Name: "demo", Endpoint: "other", Registered: true}}
	m.rows[m.section] = []docker.Resource{r}
	if m.actionAvailability("compose.unregister", r) == "" {
		t.Fatal("wrong endpoint allowed")
	}
}
func TestAvailabilityStaleToolbarAction(t *testing.T) {
	m := uxModel()
	r := m.current()
	m.rows[m.section][0].State = "created"
	m.mouseClick(hitRegion{id: "action:start", resource: r, section: m.section, token: m.modalID})
	if m.pending != nil {
		t.Fatal("stale toolbar state accepted despite refresh")
	}
}

func TestAvailabilityImageTagRemovalDoesNotInventUsageGuard(t *testing.T) {
	for _, usage := range []docker.ImageUsage{{}, {Known: true}, {Known: true, Containers: []docker.ContainerRef{{ID: "container-id", State: "running"}}}} {
		m := uxModel()
		m.section = docker.Images
		r := docker.Resource{Kind: docker.Images, Key: "image:demo:one", ID: "sha256:demo", Name: "demo:one", Target: "demo:one", Usage: usage}
		m.rows[m.section] = []docker.Resource{r}
		if reason := m.actionAvailability("legacy:remove", r); reason != "" {
			t.Fatal("non-force exact-tag removal prematurely denied", reason)
		}
		key(m, "d")
		if m.pending == nil || m.pending.Resource.Target != "demo:one" {
			t.Fatal("image tag identity lost")
		}
	}
}
func TestAvailabilityRevalidatesAsyncReadOnlyPreparation(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged", true: "refreshed"}[stale], func(t *testing.T) {
			m := uxModel()
			m.backend = &fakeOperations{}
			m.section = docker.Images
			r := fixtureRows()[0]
			r.Kind = m.section
			m.rows[m.section] = []docker.Resource{r}
			prepare := m.prepareDraft(docker.Draft{Kind: "image.history", Resource: r, Endpoint: m.endpoint})
			reply := prepare().(preparedMsg)
			reply.operation.ReadOnly = true
			if stale {
				m.rows[m.section][0].ID = "replacement"
			}
			_, cmd := m.Update(reply)
			if (cmd == nil) != stale {
				t.Fatalf("read-only asynchronous result stale=%v cmd=%v", stale, cmd != nil)
			}
			if stale && (m.busy || m.pendingOp != nil) {
				t.Fatal("stale result retained active operation")
			}
		})
	}
}
