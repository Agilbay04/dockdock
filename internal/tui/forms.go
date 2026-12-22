package tui

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"dockdock/internal/docker"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type fieldSpec struct {
	key, label, hint, initial string
	secret, checkbox          bool
	choices                   []string
}

type operationSpec struct {
	kind, label string
	section     docker.Section
	target      bool
	fields      []fieldSpec
}

type operationForm struct {
	spec     operationSpec
	resource docker.Resource
	values   map[string]string
	focus    int
	cursors  map[string]int
	error    string
}

type preparedMsg struct {
	generation uint64
	operation  docker.Operation
	err        error
}

type operationMsg struct {
	operation  docker.Operation
	doc        *docker.ComposeDocument
	output     string
	err        error
	generation uint64
}

func field(key, label, hint string) fieldSpec { return fieldSpec{key: key, label: label, hint: hint} }

func specs(s docker.Section) []operationSpec {
	items := []operationSpec{}
	if s == docker.Containers {
		for _, v := range []struct{ kind, label string }{{"start", "Start container"}, {"stop", "Stop container"}, {"restart", "Restart container"}, {"remove", "Remove container"}} {
			items = append(items, operationSpec{kind: "legacy:" + v.kind, label: v.label, section: s, target: true})
		}
		items = append(items, operationSpec{kind: "view:logs", label: "Logs", section: s, target: true}, operationSpec{kind: "view:stats", label: "Stats", section: s, target: true})
	} else if s != docker.Compose {
		items = append(items, operationSpec{kind: "legacy:remove", label: "Remove " + s.Command(), section: s, target: true})
	}
	return append(items, extraSpecs(s)...)
}

func extraSpecs(s docker.Section) []operationSpec {
	execFields := []fieldSpec{{key: "argv", label: "Command argv (JSON array)", hint: `A shell INSIDE the container is permitted; never a host shell`, initial: `["sh"]`}, field("user", "User (optional)", "Container user or UID"), field("workdir", "Work directory (optional)", "Absolute directory inside the container")}
	switch s {
	case docker.Containers:
		return []operationSpec{{"container.pause", "Pause", s, true, nil}, {"container.unpause", "Unpause", s, true, nil}, {"container.rename", "Rename", s, true, []fieldSpec{field("name", "New name", "New Docker container name")}}, {"container.exec", "Exec / Shell", s, true, execFields}}
	case docker.Compose:
		items := []operationSpec{{kind: "compose.local.attach", label: "Attach directory", section: s, fields: []fieldSpec{field("name", "Project name", "Explicit local association, even without Docker resources"), field("directory", "Existing absolute directory", composeDirectoryHint(runtime.GOOS, false)), {key: "files", label: "Compose files (ordered JSON array)", initial: `["compose.yaml"]`, hint: "Relative to directory or absolute; 1–16 existing files"}}}, {kind: "compose.create", label: "Create Compose", section: s, fields: []fieldSpec{field("name", "Project name", "Lowercase letters, digits, hyphen or underscore"), field("directory", "New absolute directory path", composeDirectoryHint(runtime.GOOS, true))}}, {kind: "local:compose.source", label: "Preview / Edit source", section: s, target: true}, {kind: "compose.unregister", label: "Unregister", section: s, target: true}}
		for _, entry := range []struct{ verb, label string }{{"up", "Up (detached)"}, {"down", "Down"}, {"start", "Start project"}, {"stop", "Stop project"}, {"restart", "Restart project"}, {"pull", "Pull services"}, {"build", "Build services"}, {"ps", "Services / Ps"}, {"logs", "Project logs"}} {
			items = append(items, operationSpec{kind: "compose:" + entry.verb, label: entry.label, section: s, target: true})
		}
		for i := range items {
			items[i].kind = strings.ReplaceAll(items[i].kind, "compose:", "compose.")
		}
		fields := append([]fieldSpec{field("service", "Service name", "Choose an exact service from Services / Ps")}, execFields...)
		items = append(items, operationSpec{"compose.exec", "Exec service", s, true, fields})
		return items
	case docker.Images:
		return []operationSpec{{"image.pull", "Pull image", s, false, []fieldSpec{field("reference", "Image reference (e.g. nginx:alpine)", "postgres:17 · ghcr.io/example/demo:1.0 · Registry traffic only after confirmation")}}, {"image.push", "Push reference", s, true, nil}, {"image.build", "Build image", s, false, []fieldSpec{field("directory", "Build context directory", "Existing local absolute directory"), field("dockerfile", "Dockerfile (optional)", "Path relative to build context or absolute"), field("tag", "Tag", "Exact image tag to create")}}, {"image.tag", "Tag reference", s, true, []fieldSpec{field("reference", "New reference", "Exact new repository:tag")}}, {"image.history", "History", s, true, nil}}
	case docker.Volumes:
		return []operationSpec{{"volume.create", "Create volume", s, false, []fieldSpec{field("name", "Name", "Explicit Docker volume name"), {key: "driver", label: "Driver", initial: "local", hint: "Volume driver name"}, {key: "options", label: "Driver options (JSON array)", initial: "[]", hint: `Example: ["type=tmpfs","device=tmpfs"]`}}}}
	case docker.Networks:
		return []operationSpec{{"network.create", "Create network", s, false, []fieldSpec{field("name", "Name", "Explicit Docker network name"), {key: "driver", label: "Driver", initial: "bridge", choices: []string{"bridge", "overlay", "macvlan", "ipvlan"}, hint: "Space/left/right changes driver"}, field("subnet", "Subnet (optional)", "CIDR, e.g. 172.28.0.0/16"), field("gateway", "Gateway (optional)", "IP inside subnet"), {key: "internal", label: "Internal network", checkbox: true, hint: "Space or click toggles"}}}, {"network.connect", "Connect container", s, true, []fieldSpec{field("container", "Container name or ID", "Resolved to a stable container ID before confirmation")}}, {"network.disconnect", "Disconnect container", s, true, []fieldSpec{field("container", "Container name or ID", "Resolved to a stable container ID before confirmation")}}}
	}
	return nil
}

func (m *Model) openOperation(spec operationSpec, r docker.Resource) tea.Cmd {
	if spec.section != m.section || !m.allowAction(spec.kind, r) {
		return nil
	}
	if m.busy {
		m.status = "An operation is already running"
		return nil
	}
	if spec.target && (r.Key == "" || !m.hasRenderedResource(r, m.section)) {
		m.status = "Select an unchanged resource first"
		return nil
	}
	if r.Project != nil && m.remoteComposeCandidate(*r.Project) {
		if button, ok := remoteComposeOperation(spec.kind); ok {
			m.openRemoteCompose(r)
			m.remote.operationKind = spec.kind
			return m.remoteComposeAction(button)
		}
	}
	m.menu = false
	m.closePane()
	m.modalID++
	if !spec.target {
		r = docker.Resource{}
	}
	if spec.kind == "local:compose.source" {
		return m.openSource()
	}
	if strings.HasPrefix(spec.kind, "legacy:") {
		m.ask(strings.TrimPrefix(spec.kind, "legacy:"))
		return nil
	}
	if strings.HasPrefix(spec.kind, "view:") {
		return m.openPane(strings.TrimPrefix(spec.kind, "view:"))
	}
	if spec.kind == "compose.local.attach" {
		if provider, ok := m.backend.(connectionProvider); ok && provider.ActiveConnection().Kind == "SSH" {
			spec.fields = append([]fieldSpec(nil), spec.fields...)
			spec.fields[0].hint = "Associate server files even without Docker resources."
			spec.fields[1].label = "Existing server directory (absolute)"
			spec.fields[1].hint = "Server path, e.g. /srv/demo. No ~ expansion or local reads."
			spec.fields[2].hint = "1–16 literal files under that server directory, in Compose order."
		}
	}
	if len(spec.fields) == 0 {
		return m.prepareDraft(docker.Draft{Kind: spec.kind, Resource: r, Values: map[string]string{}, Endpoint: m.endpoint})
	}
	values := map[string]string{}
	for _, f := range spec.fields {
		values[f.key] = f.initial
	}
	m.form = &operationForm{spec: spec, resource: r, values: values}
	return nil
}

func (m *Model) prepareDraft(d docker.Draft) tea.Cmd {
	if d.Endpoint != m.endpoint || !m.allowAction(d.Kind, d.Resource) {
		return nil
	}
	if d.Resource.Key != "" && !m.hasRenderedResource(d.Resource, d.Resource.Kind) {
		m.status = "Selected target changed/disappeared; cancel and select again"
		if m.form != nil {
			m.form.error = m.status
		}
		return nil
	}
	backend, ok := m.backend.(docker.OperationBackend)
	if !ok {
		m.status = "Operation backend unavailable"
		return nil
	}
	m.busy = true
	m.opGeneration++
	gen := m.opGeneration
	ctx, cancel := context.WithCancel(m.ctx)
	m.opCancel = cancel
	m.preparing = true
	d = docker.CloneDraft(d)
	m.formBackup = m.form
	m.form = nil
	m.status = "Validating operation…"
	return func() tea.Msg {
		o, err := backend.Prepare(ctx, d)
		return preparedMsg{generation: gen, operation: o, err: err}
	}
}

func (m *Model) editForm(text string) {
	if m.form == nil || m.form.focus >= len(m.form.spec.fields) {
		return
	}
	f := m.form.spec.fields[m.form.focus]
	if f.checkbox || len(f.choices) > 0 {
		return
	}
	m.editFormKey("", text)
}

func (m *Model) formKey(k, text string) tea.Cmd {
	f := m.form
	n := len(f.spec.fields)
	switch k {
	case "esc":
		m.form = nil
		m.modalID++
		m.status = "Form cancelled"
	case "tab":
		f.focus = (f.focus + 1) % (n + 2)
	case "shift+tab":
		f.focus = (f.focus + n + 1) % (n + 2)
	case "enter":
		if f.focus == n+1 {
			m.form = nil
			m.modalID++
			return nil
		}
		if f.focus < n {
			f.focus = (f.focus + 1) % (n + 2)
			return nil
		}
		return m.prepareDraft(docker.Draft{Kind: f.spec.kind, Resource: f.resource, Values: f.values, Endpoint: m.endpoint})
	case "backspace", "delete", "home", "end", "ctrl+u":
		m.editFormKey(k, "")
	case "space", " ", "left", "right":
		if f.focus < n {
			field := f.spec.fields[f.focus]
			if field.checkbox {
				if f.values[field.key] == "true" {
					f.values[field.key] = "false"
				} else {
					f.values[field.key] = "true"
				}
				return nil
			}
			if len(field.choices) > 0 {
				i := 0
				for j, v := range field.choices {
					if v == f.values[field.key] {
						i = j
					}
				}
				delta := 1
				if k == "left" {
					delta = -1
				}
				f.values[field.key] = field.choices[(i+delta+len(field.choices))%len(field.choices)]
				return nil
			}
		}
		m.editFormKey(k, text)
	default:
		m.editFormKey(k, text)
	}
	return nil
}

func (m *Model) operationConfirmLines() []string {
	o := m.pendingOp
	lines := []string{"Context: " + m.banner, "Operation: " + o.Draft.Kind}
	if o.Draft.Resource.Name != "" {
		lines = append(lines, "Target: "+o.Draft.Resource.Name, "ID: "+o.Draft.Resource.ID)
	}
	lines = append(lines, o.Preview...)
	choice := "Cancel"
	if m.confirmOK {
		choice = "OK"
	}
	lines = append(lines, "Focused: "+choice+" · Tab / arrows select · Enter chooses · Escape cancels")
	return wrap(strings.Join(lines, "\n"), m.confirmWidth())
}

func (m *Model) confirmCapacity() int {
	if m.width >= 76 && m.height >= 22 {
		return m.height - 9
	}
	return m.height - 6
}

func (m *Model) confirmWidth() int {
	if m.width >= 76 && m.height >= 22 {
		return min(100, m.width-6) - 4
	}
	return m.width
}

func (m *Model) canConfirmOp() bool {
	return m.width >= 76 && m.height >= 22 && len(m.operationConfirmLines()) <= m.height-10
}

func (m *Model) submitOperation(click bool) tea.Cmd {
	if m.pendingOp == nil || m.busy {
		return nil
	}
	o := *m.pendingOp
	if o.Draft.Endpoint != m.endpoint || !m.allowAction(o.Draft.Kind, o.Draft.Resource) {
		return nil
	}
	if o.Draft.Resource.Key != "" && !m.hasRenderedResource(o.Draft.Resource, o.Draft.Resource.Kind) {
		m.status = "Confirmed target changed/disappeared; cancel and select again"
		return nil
	}
	if !m.canConfirmOp() {
		m.status = "Resize to show the complete confirmation"
		return nil
	}
	m.pendingOp = nil
	m.modalID++
	m.busy = true
	return m.runOperation(o)
}

func (m *Model) runOperation(o docker.Operation) tea.Cmd {
	backend := m.backend.(docker.OperationBackend)
	creator, canCreate := m.backend.(docker.ComposeCreateBackend)
	ctx, cancel := context.WithCancel(m.ctx)
	m.opCancel = cancel
	m.opGeneration++
	gen := m.opGeneration
	m.status = "Running " + o.Draft.Kind + " · Cancel does not imply rollback"
	if o.Interactive {
		if o.Draft.Kind == "container.exec" {
			starter, ok := m.backend.(interface {
				StartInteractiveExec(context.Context, docker.Operation, uint, uint) (docker.InteractiveExecSession, error)
			})
			return func() tea.Msg {
				if !ok {
					return handoffMsg{operation: o, generation: gen, err: fmt.Errorf("interactive SDK exec backend unavailable")}
				}
				bridge := &sdkExecBridge{ctx: ctx, start: func(ctx context.Context, h, w uint) (execBridgeSession, error) {
					return starter.StartInteractiveExec(ctx, o, h, w)
				}}
				return handoffMsg{operation: o, generation: gen, bridge: bridge}
			}
		}
		return func() tea.Msg {
			cmd, err := backend.Interactive(ctx, o)
			return handoffMsg{operation: o, cmd: cmd, err: err, generation: gen}
		}
	}
	return func() tea.Msg {
		if o.Draft.Kind == "compose.create" {
			if !canCreate {
				return operationMsg{operation: o, generation: gen, err: fmt.Errorf("Create editor backend unavailable")}
			}
			doc, err := creator.CreateComposeDraft(ctx, o)
			return operationMsg{operation: o, generation: gen, doc: doc, err: err}
		}
		out, err := backend.Execute(ctx, o)
		return operationMsg{operation: o, output: out, err: err, generation: gen}
	}
}

type handoffMsg struct {
	operation  docker.Operation
	cmd        *exec.Cmd
	bridge     *sdkExecBridge
	err        error
	generation uint64
}

func (m *Model) drawForm(c *canvas) {
	f := m.form
	pw := min(100, c.w-6)
	ph := min(c.h-4, len(f.spec.fields)*2+11)
	px, py := (c.w-pw)/2, (c.h-ph)/2
	c.hits = nil
	for y := py; y < py+ph; y++ {
		c.put(px, y, pw, "", slate)
	}
	c.box(px, py, pw, ph, strings.ToUpper(f.spec.label))
	c.put(px+2, py+1, pw-4, "Context: "+m.banner+" · Tab/Shift-Tab fields · Ctrl+U clear", muted)
	focus := "Review"
	if f.focus < len(f.spec.fields) {
		focus = f.spec.fields[f.focus].label
	} else if f.focus > len(f.spec.fields) {
		focus = "Cancel"
	}
	c.put(px+2, py+2, pw-4, "Focused: "+focus, bright)
	capacity := max(1, (ph-9)/2)
	start := max(0, min(f.focus, len(f.spec.fields)-1)-capacity+1)
	for i := start; i < len(f.spec.fields) && i < start+capacity; i++ {
		field := f.spec.fields[i]
		y := py + 3 + (i-start)*2
		style := slate
		if i == f.focus {
			style = bright
		}
		c.put(px+2, y, pw-4, field.label, style)
		v := lineView(f.values[field.key], f.cursor(field.key), pw-6, i == f.focus, field.secret)
		if f.spec.kind == "image.pull" && f.values[field.key] == "" {
			v = "▏nginx:alpine (example — type a reference)"
		}
		if field.checkbox {
			v = "[ ]"
			if f.values[field.key] == "true" {
				v = "[✓]"
			}
		}
		if len(field.choices) > 0 {
			v = "‹ " + v + " ›"
		}
		valueStyle := inputStyle
		if i == f.focus {
			valueStyle = selectedStyle
		}
		c.put(px+2, y+1, pw-4, " "+v, valueStyle)
		c.region(px+2, y, pw-4, 2, hitRegion{id: fmt.Sprintf("field:%d", i), token: m.modalID})
	}
	hint := ""
	if m.transport == "SSH" && f.spec.kind == "compose.create" {
		hint = "Local files only; bind-mount paths are on the server.\nAssociation is local; no remote file editor or implicit reads."
	}
	if f.focus < len(f.spec.fields) {
		if hint == "" {
			hint = f.spec.fields[f.focus].hint
		}
	}
	for i, line := range strings.Split(hint, "\n") {
		if i >= 3 {
			break
		}
		c.put(px+2, py+ph-6+i, pw-4, line, muted)
	}
	if f.error != "" {
		c.put(px+2, py+ph-3, pw-4, f.error, danger)
	}
	if f.focus == len(f.spec.fields) {
		c.focus = "form-review"
	}
	if f.focus == len(f.spec.fields)+1 {
		c.focus = "form-cancel"
	}
	c.button(px+2, py+ph-2, "Review", hitRegion{id: "form-review", token: m.modalID})
	c.button(px+16, py+ph-2, "Cancel", hitRegion{id: "form-cancel", token: m.modalID})
}

func (m *Model) drawMenu(c *canvas) {
	items := specs(m.section)
	pw := min(74, c.w-6)
	ph := min(c.h-4, len(items)+5)
	px, py := (c.w-pw)/2, (c.h-ph)/2
	c.hits = nil
	for y := py; y < py+ph; y++ {
		c.put(px, y, pw, "", slate)
	}
	c.box(px, py, pw, ph, "ACTIONS · "+m.section.String())
	for i, spec := range items {
		hit := hitRegion{id: "op:" + spec.kind, resource: m.current(), section: m.section, token: m.modalID}
		hit.disabled = m.actionAvailability(spec.kind, m.current())
		if i == m.menuIndex {
			c.focus = hit.id
		}
		label := spec.label
		if hit.disabled != "" {
			label += " — " + hit.disabled
		}
		c.button(px+2, py+2+i, ansi.Truncate(label, pw-8, "…"), hit)
	}
	c.button(px+pw-14, py+ph-2, "Cancel", hitRegion{id: "menu-cancel", token: m.modalID})
}
