package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"dockdock/internal/safetext"
)

// Optional: explicit remote Compose channel for SSH-endpoint projects without
// local binding. Never a silent fallback: the user opens this mode on purpose.
type remoteComposeProvider interface {
	RemoteComposeOpen(context.Context, docker.ComposeProject, int) (*docker.ComposeDocument, error)
	RemoteComposeSave(context.Context, docker.ComposeDocument, string) (*docker.ComposeDocument, error)
	RemoteComposeVerb(context.Context, docker.ComposeProject, string) (string, error)
}

// remoteComposeCandidate classifies unbound SSH rows before checking channel
// availability. A host-only override is still remote; it must not fall back to
// local files. An explicit local binding always keeps local behavior.
func (m *Model) remoteComposeCandidate(p docker.ComposeProject) bool {
	if p.Endpoint != m.endpoint {
		return false
	}
	if p.SourceScope == docker.ComposeSourceServer {
		return true // Never fall back to local execution if the channel is unavailable.
	}
	if p.Registered {
		return false
	}
	provider, ok := m.backend.(connectionProvider)
	if !ok {
		return false
	}
	return provider.ActiveConnection().Kind == "SSH"
}

func (m *Model) remoteComposeAvailability() string {
	provider, ok := m.backend.(connectionProvider)
	if !ok || provider.ActiveConnection().Kind != "SSH" {
		return "On-server Compose unavailable; reconnect via SSH"
	}
	if provider.ActiveConnection().Name == "" {
		return "On-server Compose requires a named SSH Docker context, not DOCKER_HOST; use Connections"
	}
	if _, ok := m.backend.(remoteComposeProvider); !ok {
		return "On-server Compose unavailable; reconnect via SSH"
	}
	return ""
}

// remoteComposeState is the explicit remote mode for one captured project:
// edit remote source and run the fixed Compose verbs ON THE SERVER. It never
// offers shell/exec UI or any file outside the captured project.
type remoteComposeState struct {
	resource      docker.Resource
	project       docker.ComposeProject
	connection    docker.Connection
	operationKind string // nonempty for direct dashboard review; Cancel closes it
	mode          string // "", "verb"
	verb          string
	confirmOK     bool
	loading       bool
	focus         int
	err           string
}

type remoteComposeMsg struct {
	endpoint   string
	generation uint64
	verb       string
	output     string
	err        error
}

var remoteComposeButtons = []struct{ label, id, verb string }{
	{"Edit remote", "remote-edit", ""},
	{"Up", "remote-up", "up"},
	{"Down", "remote-down", "down"},
	{"Start", "remote-start", "start"},
	{"Stop", "remote-stop", "stop"},
	{"Restart", "remote-restart", "restart"},
	{"Ps", "remote-ps", "ps"},
	{"Logs", "remote-logs", "logs"},
	{"Close", "remote-close", ""},
}

// Ordinary actions enter the same review as the existing remote panel, and
// only its fixed verbs can take this route.
func remoteComposeOperation(kind string) (button string, ok bool) {
	for _, b := range remoteComposeButtons {
		if b.verb != "" && kind == "compose."+b.verb {
			return b.id, true
		}
	}
	return "", false
}

func (m *Model) openRemoteCompose(r docker.Resource) {
	p := *r.Project
	p.Files = append([]string(nil), p.Files...)
	r.Project = &p
	m.invalidateStartupProbe()
	m.filtering = false
	m.menu = false
	m.closePane()
	m.sourceGeneration++
	m.modalID++
	m.remote = &remoteComposeState{resource: r, project: p, connection: m.backend.(connectionProvider).ActiveConnection()}
}

func (m *Model) closeRemoteCompose() tea.Cmd {
	uncertain := m.remote != nil && m.remote.loading
	if uncertain {
		m.status = "Cancellation requested; server outcome may be uncertain."
	}
	if m.remoteCancel != nil {
		m.remoteCancel()
		m.remoteCancel = nil
	}
	m.remoteGeneration++
	m.remote = nil
	m.modalID++
	if uncertain {
		return m.postActionRefresh(docker.Compose)
	}
	return nil
}

func (m *Model) remoteReviewLines() []string {
	s := m.remote
	text := "Compose runs on server " + safetext.OneLine(s.connection.Name) +
		"\nVerb: " + safetext.OneLine(s.verb) + " · runs on the server" +
		"\nProject: " + safetext.OneLine(s.project.Name) +
		"\nRemote directory: " + safetext.OneLine(s.project.Directory) +
		"\nRemote files: " + safetext.OneLine(strings.Join(s.project.Files, ", ")) +
		"\nRuns docker compose over SSH on the server. Local files are not used."
	switch s.verb {
	case "down":
		text += "\nStops/removes project containers and networks. Keeps volumes and images."
	case "logs":
		text += "\nLogs may contain secrets."
	}
	return wrap(text, min(100, m.width-4)-4)
}

// remoteConfirmFits refuses approval when the complete review cannot fit.
func (m *Model) remoteConfirmFits() bool {
	return m.width >= 76 && m.height >= 22 && len(m.remoteReviewLines()) <= m.height-10
}

func (m *Model) remoteVerbAvailability(verb string) string {
	s := m.remote
	provider, ok := m.backend.(connectionProvider)
	if !ok || m.endpoint != s.project.Endpoint || provider.ActiveConnection() != s.connection {
		return "SSH endpoint changed; cancel and reopen the action"
	}
	return m.actionAvailability("compose."+verb, s.resource)
}

func (m *Model) remoteComposeAction(id string) tea.Cmd {
	s := m.remote
	if s == nil || s.loading {
		return nil
	}
	if id == "remote-close" {
		return m.closeRemoteCompose()
	}
	if id == "remote-edit" {
		return m.openRemoteEditor()
	}
	for _, b := range remoteComposeButtons {
		if b.id == id && b.verb != "" {
			if reason := m.remoteVerbAvailability(b.verb); reason != "" {
				s.err = reason
				return nil
			}
			s.mode = "verb"
			s.verb = b.verb
			s.confirmOK = false
			s.err = ""
			m.modalID++
			return nil
		}
	}
	return nil
}

// openRemoteEditor fetches the captured remote files into the existing source
// editor; Save pushes back through the guarded remote channel.
func (m *Model) openRemoteEditor() tea.Cmd {
	s := m.remote
	if s == nil || s.loading {
		return nil
	}
	if _, ok := m.backend.(remoteComposeProvider); !ok {
		s.err = "Remote Compose backend unavailable"
		return nil
	}
	p := s.project
	p.Files = append([]string{}, p.Files...)
	m.remoteGeneration++
	m.remote = nil
	m.sourceGeneration++
	active := s.connection
	m.source = &composeEditor{resource: s.resource, project: p, picker: true, preview: true, remote: true, server: safetext.OneLine(active.Name), serverIdentity: active.Identity}
	m.modalID++
	return nil
}

func (m *Model) cancelRemoteReview() tea.Cmd {
	if m.remote.operationKind != "" {
		return m.closeRemoteCompose()
	}
	m.remote.mode = ""
	m.remote.err = ""
	m.modalID++
	return nil
}

func (m *Model) remoteComposeKey(k string) tea.Cmd {
	s := m.remote
	if s == nil {
		return nil
	}
	if k == "ctrl+c" {
		m.Close()
		return tea.Quit
	}
	if s.mode == "verb" {
		if s.loading {
			if k == "esc" {
				return m.closeRemoteCompose()
			}
			return nil
		}
		switch k {
		case "esc":
			return m.cancelRemoteReview()
		case "tab", "shift+tab", "left", "right", "up", "down":
			s.confirmOK = !s.confirmOK
			m.modalID++
		case "enter":
			if !s.confirmOK {
				return m.cancelRemoteReview()
			}
			return m.remoteComposeSubmit()
		}
		return nil
	}
	switch k {
	case "esc":
		return m.closeRemoteCompose()
	case "tab":
		s.focus = (s.focus + 1) % len(remoteComposeButtons)
	case "shift+tab":
		s.focus = (s.focus + len(remoteComposeButtons) - 1) % len(remoteComposeButtons)
	case "enter":
		return m.remoteComposeAction(remoteComposeButtons[s.focus].id)
	}
	m.modalID++
	return nil
}

func (m *Model) remoteComposeClick(h hitRegion) tea.Cmd {
	s := m.remote
	if s == nil || h.token != m.modalID {
		return nil
	}
	if s.mode == "verb" {
		if s.loading {
			if h.id == "remote-cancel" {
				return m.closeRemoteCompose()
			}
			return nil
		}
		switch h.id {
		case "remote-ok":
			return m.remoteComposeSubmit()
		case "remote-cancel":
			return m.cancelRemoteReview()
		}
		return nil
	}
	return m.remoteComposeAction(h.id)
}

// remoteComposeSubmit runs one fixed verb on the server through the bounded
// channel; nothing runs locally and nothing is persisted.
func (m *Model) remoteComposeSubmit() tea.Cmd {
	s := m.remote
	if s == nil || s.loading || s.mode != "verb" {
		return nil
	}
	// The remote modal is exclusive: no other action can be active behind it.
	if !m.remoteConfirmFits() {
		s.err = "Resize to show complete confirmation"
		return nil
	}
	if reason := m.remoteVerbAvailability(s.verb); reason != "" {
		s.err = reason
		return nil
	}
	backend, ok := m.backend.(remoteComposeProvider)
	if !ok {
		s.err = "Remote Compose backend unavailable"
		return nil
	}
	p, verb := s.project, s.verb
	m.remoteGeneration++
	generation := m.remoteGeneration
	endpoint := m.endpoint
	if m.remotePending == nil {
		m.remotePending = make(map[uint64]string)
	}
	m.remotePending[generation] = endpoint
	ctx, cancel := context.WithCancel(m.ctx)
	m.remoteCancel = cancel
	s.loading = true
	s.err = ""
	m.modalID++
	return func() tea.Msg {
		defer cancel()
		if err := ctx.Err(); err != nil {
			return remoteComposeMsg{endpoint: endpoint, generation: generation, verb: verb, err: err}
		}
		out, err := backend.RemoteComposeVerb(ctx, p, verb)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return remoteComposeMsg{endpoint: endpoint, generation: generation, verb: verb, output: out, err: err}
	}
}

func (m *Model) remoteComposeResult(msg remoteComposeMsg) tea.Cmd {
	endpoint, pending := m.remotePending[msg.generation]
	if !pending || endpoint != msg.endpoint {
		return nil
	}
	delete(m.remotePending, msg.generation)
	if endpoint != m.endpoint {
		return nil
	}
	if m.remote == nil || !m.remote.loading || msg.generation != m.remoteGeneration {
		// A cancelled request can still mutate the server after an earlier
		// reconciliation. Invalidate again without reviving its old dialog.
		return m.postActionRefresh(docker.Compose)
	}
	m.remote.loading = false
	m.remoteCancel = nil
	m.modalID++
	if msg.err != nil {
		m.remote.err = docker.CleanError(msg.err.Error())
		return m.postActionRefresh(docker.Compose)
	}
	m.closeRemoteCompose()
	m.closePane()
	m.pane.mode = "output"
	m.pane.title = "Remote compose " + safetext.OneLine(msg.verb)
	m.pane.content = safetext.Safe(msg.output)
	m.status = "Remote Compose " + safetext.OneLine(msg.verb) + " ran on the server; no local files were used"
	return m.postActionRefresh(m.section)
}

func (m *Model) drawRemoteCompose(c *canvas) {
	s := m.remote
	c.hits = nil
	pw, ph := min(100, c.w-4), c.h-4
	px, py := (c.w-pw)/2, 2
	for y := py; y < py+ph; y++ {
		c.put(px, y, pw, "", slate)
	}
	c.box(px, py, pw, ph, "REMOTE COMPOSE")
	c.put(px+2, py+1, pw-4, "Compose runs on server "+safetext.OneLine(s.connection.Name), bright)
	c.put(px+2, py+2, pw-4, "Project: "+safetext.OneLine(s.project.Name)+" · Remote directory: "+safetext.OneLine(s.project.Directory), slate)
	c.put(px+2, py+3, pw-4, "Remote files: "+safetext.OneLine(strings.Join(s.project.Files, ", ")), slate)
	if s.mode == "verb" {
		lines := m.remoteReviewLines()
		for i, line := range lines {
			if i < ph-6 {
				c.put(px+2, py+2+i, pw-4, line, slate)
			}
		}
		message := s.err
		if s.loading {
			message = "Working on the server… Esc cancels"
		}
		c.put(px+2, py+ph-4, pw-4, message, warning)
		disabled := ""
		if s.loading {
			disabled = "Remote request already in progress"
		} else if !m.remoteConfirmFits() {
			disabled = "Resize to show complete confirmation"
		} else {
			disabled = m.remoteVerbAvailability(s.verb)
		}
		if s.confirmOK {
			c.focus = "remote-ok"
		} else {
			c.focus = "remote-cancel"
		}
		c.button(px+2, py+ph-3, "OK", hitRegion{id: "remote-ok", token: m.modalID, disabled: disabled})
		c.button(px+12, py+ph-3, "Cancel", hitRegion{id: "remote-cancel", token: m.modalID})
		c.put(px+2, py+ph-2, pw-4, "Tab / arrows focus · Enter chooses · Esc cancels (default)", muted)
		return
	}
	message := s.err
	if s.loading {
		message = "Working on the server… Esc cancels"
	}
	c.put(px+2, py+ph-5, pw-4, message, warning)
	rows := [][]int{{0, 1, 2, 3}, {4, 5, 6, 7, 8}}
	for r, row := range rows {
		x := px + 2
		for _, i := range row {
			item := remoteComposeButtons[i]
			if s.focus == i {
				c.focus = item.id
			}
			disabled := ""
			if s.loading {
				disabled = "Remote request already in progress"
			} else if item.verb != "" {
				disabled = m.remoteVerbAvailability(item.verb)
			}
			c.button(x, py+ph-4+r, item.label, hitRegion{id: item.id, token: m.modalID, disabled: disabled})
			x += len(item.label) + 5
		}
	}
	c.put(px+2, py+ph-2, pw-4, "Tab buttons · Enter runs on the server after review · Esc closes", muted)
}
