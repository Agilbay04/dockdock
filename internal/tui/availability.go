package tui

import (
	"dockdock/internal/docker"
	"strconv"
	"strings"
)

// actionAvailability is the single retained-metadata policy. An empty reason
// permits entry, not execution: backend preflight remains the final authority.
func (m *Model) actionAvailability(kind string, r docker.Resource) string {
	var spec *operationSpec
	for _, candidate := range specs(m.section) {
		if candidate.kind == kind {
			copy := candidate
			spec = &copy
			break
		}
	}
	if kind == "compose.attach" && m.section == docker.Compose {
		spec = &operationSpec{kind: kind, section: m.section, target: true}
	}
	if kind == "builder.cache.prune" && m.pane.mode == "disk" {
		spec = &operationSpec{kind: kind, section: m.section}
	}
	if kind == "view:detail" {
		spec = &operationSpec{kind: kind, section: m.section, target: true}
	}
	if spec == nil {
		return "Action is not available in this section"
	}
	if m.busy {
		return "An operation is already running"
	}
	if spec.target {
		if r.Key == "" || r.ID == "" || r.Name == "" || r.Target == "" {
			return "Select a resource first"
		}
		if r.Kind != m.section || !m.hasRenderedResource(r, m.section) {
			return "Selected target changed/disappeared; select again"
		}
		for _, current := range m.rows[m.section] {
			if current.Key == r.Key && current.State != r.State {
				return "Selected state changed; select again"
			}
		}
	}
	if m.section == docker.Containers {
		switch kind {
		case "legacy:start", "legacy:remove":
			if r.State != "created" && r.State != "exited" && r.State != "dead" {
				return "Action requires a created, exited or dead container"
			}
		case "legacy:stop", "legacy:restart", "container.pause", "container.exec", "view:stats":
			if r.State != "running" {
				return "Action requires a running, unpaused container"
			}
		case "container.unpause":
			if r.State != "paused" {
				return "Unpause requires a paused container"
			}
		}
	}
	if m.section == docker.Networks && kind == "legacy:remove" && (r.Name == "bridge" || r.Name == "host" || r.Name == "none") {
		return "Built-in network removal is forbidden"
	}
	if m.section == docker.Compose && spec.target {
		if r.Project == nil {
			return "Compose project metadata unavailable"
		}
		if r.Project.Endpoint != "" && r.Project.Endpoint != m.endpoint {
			return "Compose endpoint changed; select again"
		}
		switch kind {
		case "compose.unregister":
			if !r.Project.Registered {
				return "Discovered only; no private registration to remove"
			}
		case "compose.start", "compose.down", "compose.stop", "compose.restart", "compose.exec":
			existing, running, startable := composeRetainedState(r.State)
			if !existing {
				return "Existing project resources unknown; use Up or Ps first"
			}
			if kind == "compose.start" && !startable {
				return "No known stopped services to start; use Ps for exact service state"
			}
			if (kind == "compose.stop" || kind == "compose.restart" || kind == "compose.exec") && !running {
				return "No known running services; use Ps for exact service state"
			}
		}
	}
	return ""
}

// Aggregate state permits entry only. In particular, running(n) does not prove
// the service entered in the Exec form is running; Docker enforces that at exec.
func composeRetainedState(state string) (existing, running, startable bool) {
	if state == "discovered" || state == "stopped" {
		return true, false, true
	}
	for _, part := range strings.Split(state, ",") {
		part = strings.TrimSpace(part)
		verb, count, ok := strings.Cut(part, "(")
		if !ok || !strings.HasSuffix(count, ")") {
			return false, false, false
		}
		n, err := strconv.Atoi(strings.TrimSuffix(count, ")"))
		if err != nil || n <= 0 {
			return false, false, false
		}
		switch verb {
		case "running":
			running = true
		case "exited", "created", "dead":
			startable = true
		case "paused", "restarting", "removing":
		default:
			return false, false, false
		}
		existing = true
	}
	return existing, running, startable
}

func (m *Model) allowAction(kind string, r docker.Resource) bool {
	if reason := m.actionAvailability(kind, r); reason != "" {
		m.status = reason
		return false
	}
	return true
}

func (m *Model) contextualActionBar() string {
	var rows []string
	for _, b := range actionBindings(m.section) {
		if m.actionAvailability(b.kind, m.current()) == "" {
			rows = append(rows, b.key+" "+b.label)
		}
	}
	rows = append(rows, "a Actions", "F2 Connections", "g Disk Usage", "? help")
	return strings.Join(rows, " · ")
}

func (m *Model) toolbarAvailability(id string, r docker.Resource) string {
	switch {
	case id == "menu" || id == "refresh":
		return ""
	case id == "source":
		return m.actionAvailability("local:compose.source", r)
	case id == "new":
		for _, spec := range specs(m.section) {
			if !spec.target {
				return m.actionAvailability(spec.kind, r)
			}
		}
	case strings.HasPrefix(id, "action:"):
		return m.actionAvailability("legacy:"+strings.TrimPrefix(id, "action:"), r)
	case strings.HasPrefix(id, "op:"):
		return m.actionAvailability(strings.TrimPrefix(id, "op:"), r)
	case strings.HasPrefix(id, "view:"):
		return m.actionAvailability(id, r)
	}
	return "Action unavailable"
}
