package tui

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

// Keep the real Prepare boundary in the regression so an incorrect route
// produces the actual diagnostic. The fake context and stubbed server
// verb do not contact a server or a Docker daemon.
type composeEntryBackend struct {
	*remoteComposeBackend
	engine     docker.Docker
	prepared   []docker.Draft
	dispatched docker.ComposeProject
}

func (b *composeEntryBackend) Prepare(ctx context.Context, draft docker.Draft) (docker.Operation, error) {
	b.prepared = append(b.prepared, draft)
	return b.engine.Prepare(ctx, draft)
}

func (b *composeEntryBackend) Execute(_ context.Context, o docker.Operation) (string, error) {
	if !b.engine.Endpoint.Remote() || (o.Project != nil && o.Project.Registered) {
		return "local-source output", nil
	}
	panic("unexpected local Execute for discovered SSH source")
}

func (*composeEntryBackend) Interactive(context.Context, docker.Operation) (*exec.Cmd, error) {
	panic("unexpected interactive handoff in entry test")
}

func (b *composeEntryBackend) RemoteComposeVerb(ctx context.Context, p docker.ComposeProject, verb string) (string, error) {
	b.dispatched = p
	return b.remoteComposeBackend.RemoteComposeVerb(ctx, p, verb)
}

type composeEntryContextRunner struct{ docker.Executor }

func (r composeEntryContextRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if slices.Equal(args, []string{"context", "inspect", "lab"}) {
		return []byte(`[{"Name":"lab","Endpoints":{"docker":{"Host":"ssh://ops@lab.example.test:2222"}}}]`), nil
	}
	return r.Executor.Run(ctx, args...)
}

func composeEntryFixture(t *testing.T) (*Model, *composeEntryBackend, docker.Resource) {
	t.Helper()
	b, r := remoteComposeFixture()
	runner := composeEntryContextRunner{&composeRunner{}}
	ep, err := docker.ResolveEndpoint(context.Background(), runner, "lab", nil)
	if err != nil {
		t.Fatal(err)
	}
	engine := docker.Docker{Exec: runner, Endpoint: ep}
	if _, err := engine.RemoteTarget(); err != nil {
		t.Fatalf("named SSH context fixture cannot use the on-server channel: %v", err)
	}
	b.active = engine.ActiveConnection()
	r.Project.Endpoint = engine.Endpoint.Identity()
	r.State = "running(1), exited(1)"
	m := NewModel(context.Background(), &composeEntryBackend{remoteComposeBackend: b, engine: engine}, "lab", r.Project.Endpoint)
	t.Cleanup(m.Close)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{r}
	m.selected[docker.Compose] = r.Key
	return m, m.backend.(*composeEntryBackend), r
}

func clickComposeEntry(t *testing.T, m *Model, label string) tea.Cmd {
	t.Helper()
	_, cmd := m.Update(renderedClick(t, m.View(), label)())
	return cmd
}

func TestSSHComposeHostOverrideRequiresNamedContext(t *testing.T) {
	m, b, r := composeEntryFixture(t)
	ep, err := docker.ResolveEndpoint(context.Background(), b.engine.Exec, "", []string{"DOCKER_HOST=" + b.active.Address})
	if err != nil {
		t.Fatal(err)
	}
	b.engine.Endpoint = ep
	if _, err := b.engine.RemoteTarget(); err == nil {
		t.Fatal("backend unexpectedly accepted host-only SSH as an on-server target")
	}
	b.active = b.engine.ActiveConnection()
	m.endpoint, r.Project.Endpoint = b.active.Identity, b.active.Identity
	for _, tc := range []struct{ key, kind string }{
		{"p", "compose.ps"}, {"u", "compose.up"}, {"P", "compose.pull"}, {"e", "local:compose.source"},
	} {
		if reason := m.actionAvailability(tc.kind, r); !strings.Contains(reason, "named SSH Docker context") || !strings.Contains(reason, "DOCKER_HOST") {
			t.Errorf("%s availability: %q", tc.kind, reason)
		}
		if cmd := key(m, tc.key); cmd != nil || m.remote != nil || m.source != nil || m.form != nil {
			t.Fatalf("%s entered a workflow without a named SSH context", tc.kind)
		}
		if !strings.Contains(m.status, "named SSH Docker context") {
			t.Errorf("%s status: %q", tc.kind, m.status)
		}
	}
	m.openSource()
	if m.source != nil || m.remote != nil || !strings.Contains(m.status, "named SSH Docker context") {
		t.Fatal("direct Source entry did not explain the requirement", m.status)
	}
	r.Project.Registered = true
	key(m, "e")
	if m.source == nil || m.source.remote || m.remote != nil {
		t.Fatal("explicit local Source binding should still work with host-only SSH", m.status)
	}
}

func TestSSHComposeMainEntryReviewsOnServer(t *testing.T) {
	for _, tc := range []struct{ name, key, button, verb string }{
		{name: "Ps shortcut", key: "p", verb: "ps"},
		{name: "Down toolbar", button: "[ Down ]", verb: "down"},
		{name: "Up toolbar", button: "[ Up ]", verb: "up"},
		{name: "Start Actions", button: "[ Start project ]", verb: "start"},
		{name: "Stop shortcut", key: "S", verb: "stop"},
		{name: "Restart Actions", button: "[ Restart project ]", verb: "restart"},
		{name: "Logs Actions", button: "[ Project logs ]", verb: "logs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b, _ := composeEntryFixture(t)
			open := func() tea.Cmd {
				if strings.HasSuffix(tc.name, " Actions") {
					clickComposeEntry(t, m, "[ Actions ]")
				}
				if tc.button != "" {
					return clickComposeEntry(t, m, tc.button)
				}
				return key(m, tc.key)
			}
			if cmd := open(); cmd != nil {
				// On the unfixed path this completes the actual local Prepare.
				m.Update(cmd())
			}
			view := ansi.Strip(m.View().Content)
			for _, want := range []string{"Compose runs on server lab", "Verb: " + tc.verb, "Project: app", "Remote directory: /srv/app", "/srv/app/docker-compose.yml", "[ OK ]", "[ Cancel ]"} {
				if !strings.Contains(view, want) {
					t.Fatalf("missing %q in server review; status: %q", want, m.status)
				}
			}
			if cmd := key(m, "enter"); cmd != nil || len(b.prepared) != 0 || len(b.verbs) != 0 || m.remote != nil {
				t.Fatal("default Cancel should return directly to Compose without dispatch")
			}
			if cmd := open(); cmd != nil {
				t.Fatal("opening review scheduled work before approval")
			}
			cmd := clickComposeEntry(t, m, "[ OK ]")
			if cmd == nil || len(b.verbs) != 0 || len(b.prepared) != 0 {
				t.Fatal("approval must schedule only asynchronous remote work")
			}
			m.Update(cmd())
			if len(b.verbs) != 1 || b.verbs[0] != tc.verb || len(b.prepared) != 0 {
				t.Fatal("wrong dispatch", b.verbs, b.prepared)
			}
		})
	}
}

func TestSSHComposeMainEntryExplainsUnavailableVerbs(t *testing.T) {
	m, b, _ := composeEntryFixture(t)
	for _, tc := range []struct{ key, label, reason string }{
		{"P", "Pull services", "No on-server Pull; use the server CLI"},
		{"B", "Build services", "No on-server Build; use the server CLI"},
		{"x", "Exec service", "No on-server service Exec; use Containers > Exec"},
	} {
		if cmd := key(m, tc.key); cmd != nil || m.form != nil || m.remote != nil || m.status != tc.reason {
			t.Fatalf("%s did not explain unavailability: %q", tc.label, m.status)
		}
		clickComposeEntry(t, m, "[ Actions ]")
		if !strings.Contains(ansi.Strip(m.View().Content), tc.label+" — "+tc.reason) {
			t.Fatalf("Actions menu did not explain %s", tc.label)
		}
		if cmd := clickComposeEntry(t, m, tc.label+" — "+tc.reason); cmd != nil || m.status != tc.reason {
			t.Fatalf("disabled %s click did not explain unavailability", tc.label)
		}
		key(m, "esc")
	}
	if len(b.verbs) != 0 || len(b.prepared) != 0 {
		t.Fatal("unsupported action reached a backend", b.verbs, b.prepared)
	}
}

func TestSSHComposeMainEntryPreservesLocalSourceOperations(t *testing.T) {
	for _, binding := range []string{"discovered Local", "explicit binding on SSH"} {
		t.Run(binding, func(t *testing.T) {
			d, p, _ := discoveredFixture(t)
			b, _ := remoteComposeFixture()
			if binding == "explicit binding on SSH" {
				d.Endpoint = docker.Endpoint{Host: b.active.Address}
				p.Endpoint, p.Registered = d.Endpoint.Identity(), true
				if err := d.Store.Register(context.Background(), p); err != nil {
					t.Fatal(err)
				}
			}
			b.active = d.ActiveConnection()
			backend := &composeEntryBackend{remoteComposeBackend: b, engine: d}
			m := NewModel(context.Background(), backend, "fixture", d.Endpoint.Identity())
			t.Cleanup(m.Close)
			m.Update(tea.WindowSizeMsg{Width: 144, Height: 42})
			m.section = docker.Compose
			rows, err := d.List(context.Background(), docker.Compose)
			if err != nil || len(rows) != 1 {
				t.Fatal("local source fixture", rows, err)
			}
			m.rows[docker.Compose] = rows
			m.selected[docker.Compose] = p.Name
			for _, tc := range []struct{ key, kind string }{{"p", "compose.ps"}, {"P", "compose.pull"}, {"B", "compose.build"}} {
				cmd := key(m, tc.key)
				if cmd == nil || m.remote != nil {
					t.Fatal("local operation did not prepare", tc.kind, m.status)
				}
				msg := cmd().(preparedMsg)
				o := msg.operation
				if msg.err != nil || o.Draft.Kind != tc.kind || o.Project == nil || !slices.Equal(o.Project.Files, p.Files) {
					t.Fatal("local Prepare did not capture source files", tc.kind, msg.err)
				}
				_, run := m.Update(msg)
				if tc.kind == "compose.ps" {
					if run == nil || m.pendingOp != nil {
						t.Fatal("local read-only Ps should keep its existing dispatch")
					}
					m.Update(run())
					key(m, "esc") // close the local Ps output pane
				} else {
					if run != nil || m.pendingOp == nil {
						t.Fatal("local mutation must enter review")
					}
					key(m, "enter") // default Cancel; do not execute
				}
			}
			if cmd := key(m, "x"); cmd != nil || m.form == nil || m.form.spec.kind != "compose.exec" || m.remote != nil || len(b.verbs) != 0 {
				t.Fatal("local service Exec form did not open", m.status)
			}
		})
	}
}

func TestSSHComposeMainEntryPinsReviewAndDispatch(t *testing.T) {
	m, b, r := composeEntryFixture(t)
	r.Project.Files = append(r.Project.Files, "/srv/app/override.yaml")
	want := append([]string(nil), r.Project.Files...)
	key(m, "p")
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, strings.Join(want, ", ")) {
		t.Fatal("ordered files missing from review")
	}
	cmd := clickComposeEntry(t, m, "[ OK ]")
	if cmd == nil {
		t.Fatal("approval did not schedule dispatch")
	}
	r.Project.Files[0] = "/srv/app/different.yaml"
	m.Update(cmd())
	p := b.dispatched
	if p.Name != r.Name || p.Endpoint != m.endpoint || p.Directory != r.Project.Directory || !slices.Equal(p.Files, want) {
		t.Fatalf("dispatch lost captured authority: %+v", p)
	}
}

func TestSSHComposeSourcePanelSharesLifecycleAvailability(t *testing.T) {
	for _, tc := range []struct{ state, label, kind, reason string }{
		{"running(1)", "Start", "start", "No known stopped services"},
		{"discovered", "Start", "start", "No known stopped services"},
		{"exited(1)", "Stop", "stop", "No known running services"},
		{"exited(1)", "Restart", "restart", "No known running services"},
		{"unknown", "Down", "down", "Existing project resources unknown"},
	} {
		t.Run(tc.kind+"/"+tc.state, func(t *testing.T) {
			m, b, r := composeEntryFixture(t)
			r.State = tc.state
			m.rows[docker.Compose][0] = r
			want := m.actionAvailability("compose."+tc.kind, r)
			if !strings.Contains(want, tc.reason) {
				t.Fatalf("main action availability: %q", want)
			}
			key(m, "e")
			if cmd := clickComposeEntry(t, m, "[ "+tc.label+" ]"); cmd != nil || m.remote.mode != "" || m.remote.err != want || len(b.verbs) != 0 {
				t.Fatalf("Source panel did not share availability: mode=%q error=%q", m.remote.mode, m.remote.err)
			}
		})
	}
}

func TestSSHComposeSourcePanelRechecksLifecycleOnApproval(t *testing.T) {
	for _, changed := range []bool{false, true} {
		m, b, _ := composeEntryFixture(t)
		key(m, "e")
		clickComposeEntry(t, m, "[ Stop ]")
		if m.remote.mode != "verb" {
			t.Fatal("running project did not enter Stop review")
		}
		if changed {
			m.rows[docker.Compose][0].State = "exited(1)"
		}
		cmd := clickComposeEntry(t, m, "[ OK ]")
		if changed {
			if cmd != nil || !strings.Contains(m.remote.err, "Selected state changed") || len(b.verbs) != 0 {
				t.Fatal("stale approval dispatched or did not explain the change", m.remote.err)
			}
			continue
		}
		if cmd == nil {
			t.Fatal("unchanged eligible approval did not schedule Stop")
		}
		m.Update(cmd())
		if !slices.Equal(b.verbs, []string{"stop"}) {
			t.Fatal("wrong dispatch", b.verbs)
		}
	}
}

func TestSSHComposeMainEntryRejectsStaleReview(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		change       func(*Model, *composeEntryBackend, docker.Resource)
	}{
		{"SSH connection", "SSH endpoint changed", func(_ *Model, b *composeEntryBackend, _ docker.Resource) {
			b.active.Identity = "replacement"
			b.active.Name = "other-server"
		}},
		{"project binding", "Selected target changed", func(_ *Model, _ *composeEntryBackend, r docker.Resource) {
			r.Project.Registered = true
		}},
		{"project state", "Selected state changed", func(m *Model, _ *composeEntryBackend, _ docker.Resource) {
			m.rows[docker.Compose][0].State = "unknown"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b, r := composeEntryFixture(t)
			clickComposeEntry(t, m, "[ Down ]")
			tc.change(m, b, r)
			if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Compose runs on server lab") {
				t.Fatal("review switched targets")
			}
			if cmd := clickComposeEntry(t, m, "[ OK ]"); cmd != nil || len(b.prepared) != 0 || len(b.verbs) != 0 || !strings.Contains(m.remote.err, tc.reason) {
				t.Fatal("stale review not rejected without dispatch", m.remote.err)
			}
		})
	}
}
