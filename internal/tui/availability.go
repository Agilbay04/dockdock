package tui

import (
	"dockdock/internal/docker"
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
	if kind == "compose.local.attach" {
		if provider, ok := m.backend.(interface{ ComposeAttachAvailability() string }); ok {
			return provider.ComposeAttachAvailability()
		}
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
		onServer := m.remoteComposeCandidate(*r.Project)
		if onServer {
			_, remote := remoteComposeOperation(kind)
			if remote || kind == "local:compose.source" || kind == "compose.pull" || kind == "compose.build" || kind == "compose.exec" {
				if reason := m.remoteComposeAvailability(); reason != "" {
					return reason
				}
			}
			switch kind {
			case "compose.pull":
				return "No on-server Pull; use the server CLI"
			case "compose.build":
				return "No on-server Build; use the server CLI"
			case "compose.exec":
				return "No on-server service Exec; use Containers > Exec"
			}
			if remote {
				return docker.ComposeLifecycleUnavailable(strings.TrimPrefix(kind, "compose."), r.State)
			}
		}
		switch kind {
		case "compose.attach":
			if r.Project.SourceScope == docker.ComposeSourceServer {
				return "Unregister the on-server source before associating local files"
			}
		case "compose.unregister":
			if !r.Project.Registered {
				return "Discovered only; no private registration to remove"
			}
		case "compose.start", "compose.down", "compose.stop", "compose.restart", "compose.exec":
			if !onServer && kind == "compose.start" && r.State == "discovered" {
				return "" // Preserve existing local-source Start behavior.
			}
			return docker.ComposeLifecycleUnavailable(strings.TrimPrefix(kind, "compose."), r.State)
		}
	}
	return ""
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
