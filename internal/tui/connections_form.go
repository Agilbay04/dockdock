package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
)

func (m *Model) startConnectionAdd() {
	s := m.connections
	if reason := m.connectionActionReason("add"); reason != "" {
		s.err = reason
		return
	}
	s.mode = "add"
	s.focus = 0
	s.values = [4]string{}
	s.cursors = [4]int{}
	s.err = ""
	m.modalID++
}
func (m *Model) startConnectionRemove() {
	s := m.connections
	if reason := m.connectionActionReason("remove"); reason != "" {
		s.err = reason
		return
	}
	s.target = s.rows[s.selected]
	s.mode = "remove"
	s.approved = false
	s.err = ""
	m.modalID++
}

// startConnectionEdit opens the 4-field form prefilled from the captured row.
// The Name field is read-only: context rename is not atomic in this version.
func (m *Model) startConnectionEdit() {
	s := m.connections
	if reason := m.connectionActionReason("edit"); reason != "" {
		s.err = reason
		return
	}
	s.target = s.rows[s.selected]
	in, ok := docker.SSHAddressFields(s.target.Address)
	if !ok {
		s.err = "Captured connection metadata cannot be edited"
		return
	}
	s.mode = "edit"
	s.focus = 1
	s.values = [4]string{s.target.Name, in.Host, in.User, in.Port}
	s.cursors = [4]int{0, len([]rune(in.Host)), len([]rune(in.User)), len([]rune(in.Port))}
	s.err = ""
	m.modalID++
}
func (m *Model) connectionEdit(k, text string) {
	s := m.connections
	if s == nil || s.loading || (s.mode != "add" && s.mode != "edit") || s.focus >= 4 || m.width < 76 || m.height < 22 {
		return
	}
	if s.mode == "edit" && s.focus == 0 {
		// Name is fixed (immutable); the row is display-only.
		return
	}
	editLine(&s.values[s.focus], &s.cursors[s.focus], k, text, 2048)
}
func (m *Model) reviewConnectionAdd() {
	s := m.connections
	in := docker.SSHConnection{Name: s.values[0], Host: s.values[1], User: s.values[2], Port: s.values[3]}
	if _, err := docker.ValidateSSHConnection(in); err != nil {
		s.err = err.Error()
		return
	}
	s.input = in
	s.mode = "create"
	s.approved = false
	s.err = ""
	m.modalID++
}

// reviewConnectionEdit validates pure literal fields against the captured
// target; the name always comes from the captured row, never from input. The
// captured row must still be present unchanged before review is offered.
func (m *Model) reviewConnectionEdit() {
	s := m.connections
	found := false
	for _, row := range s.rows {
		if row == s.target {
			found = true
		}
	}
	if !found {
		s.err = "Connection changed; refresh Connections"
		return
	}
	in := docker.SSHConnection{Name: s.target.Name, Host: s.values[1], User: s.values[2], Port: s.values[3]}
	if _, err := docker.ValidateSSHConnection(in); err != nil {
		s.err = err.Error()
		return
	}
	s.input = in
	s.mode = "update"
	s.approved = false
	s.err = ""
	m.modalID++
}
func (m *Model) cancelConnectionForm() {
	s := m.connections
	if s.mode == "create" {
		s.mode = "add"
		s.focus = 4
	} else if s.mode == "update" {
		s.mode = "edit"
		s.focus = 4
	} else {
		s.mode = ""
		s.focus = 0
	}
	s.err = ""
	m.modalID++
}
func (m *Model) connectionFormKey(k, text string) tea.Cmd {
	s := m.connections
	if k == "ctrl+c" {
		m.Close()
		return tea.Quit
	}
	if (m.width < 76 || m.height < 22) && k != "esc" {
		return nil
	}
	if s.loading {
		if k == "esc" {
			m.closeConnections()
		}
		return nil
	}
	if k == "esc" {
		m.cancelConnectionForm()
		return nil
	}
	if s.mode == "add" || s.mode == "edit" {
		switch k {
		case "tab":
			s.focus = (s.focus + 1) % 6
		case "shift+tab":
			s.focus = (s.focus + 5) % 6
		case "enter":
			if s.focus == 5 {
				m.cancelConnectionForm()
			} else if s.focus == 4 {
				if s.mode == "edit" {
					m.reviewConnectionEdit()
				} else {
					m.reviewConnectionAdd()
				}
			} else {
				s.focus++
			}
		default:
			m.connectionEdit(k, text)
		}
		return nil
	}
	switch k {
	case "tab", "shift+tab", "left", "right", "up", "down":
		s.approved = !s.approved
	case "enter":
		if !s.approved {
			m.cancelConnectionForm()
			return nil
		}
		return m.submitConnectionMetadata()
	}
	return nil
}
func (m *Model) connectionFormClick(h hitRegion) tea.Cmd {
	s := m.connections
	if s.loading {
		if h.id == "connection-cancel" {
			m.closeConnections()
		}
		return nil
	}
	switch h.id {
	case "connection-cancel":
		m.cancelConnectionForm()
	case "connection-field":
		if (s.mode == "add" || s.mode == "edit") && h.index >= 0 && h.index < 4 {
			s.focus = h.index
		}
	case "connection-review":
		if s.mode == "add" {
			m.reviewConnectionAdd()
		} else if s.mode == "edit" {
			m.reviewConnectionEdit()
		}
	case "connection-ok":
		return m.submitConnectionMetadata()
	}
	return nil
}
func (m *Model) connectionReviewLines() []string {
	s := m.connections
	var text string
	switch s.mode {
	case "create":
		address, _ := docker.ValidateSSHConnection(s.input)
		text = "Add SSH context: " + s.input.Name + "\nAddress: " + address + "\nWrites Docker CLI global context metadata only.\nDoes not connect or change the CLI current context.\nNo SSH config, keys or known_hosts changes."
	case "update":
		address, _ := docker.ValidateSSHConnection(docker.SSHConnection{Name: "validation", Host: s.input.Host, User: s.input.User, Port: s.input.Port})
		text = "Edit context: " + s.input.Name + " (name is fixed)\nAddress: " + address + "\nWrites Docker CLI global context metadata only.\nDoes not connect or change the CLI current context.\nNo SSH config, keys or known_hosts changes."
	default:
		text = "Remove context: " + s.target.Name + "\nAddress: " + s.target.Address + "\nIdentity: " + s.target.Identity + "\nDeletes Docker CLI global context metadata.\nNo server resources, SSH keys or known_hosts are deleted."
	}
	return wrap(text, min(100, m.width-4)-4)
}
func (m *Model) connectionConfirmationFits() bool {
	return m.width >= 76 && m.height >= 22 && len(m.connectionReviewLines()) <= m.height-10
}
func (m *Model) connectionRemoveReason(c docker.Connection) string {
	active := m.backend.(connectionProvider).ActiveConnection()
	if c.Name == "default" || c.Name == active.Name || c.Identity == m.endpoint || c.Current {
		return "Default, app-active and CLI-current contexts cannot be removed"
	}
	if c.Name == "" || c.Identity == "" {
		return "Captured connection identity unavailable"
	}
	return ""
}
func (m *Model) submitConnectionMetadata() tea.Cmd {
	s := m.connections
	if reason := m.connectionBlockReason(); reason != "" {
		if s != nil {
			s.err = reason
		}
		return nil
	}
	if s == nil || s.loading || !m.connectionConfirmationFits() {
		if s != nil {
			s.err = "Resize to show complete confirmation"
		}
		return nil
	}
	backend := m.backend.(connectionProvider)
	kind, input, target := s.mode, s.input, s.target
	if kind != "create" && kind != "remove" && kind != "update" {
		return nil
	}
	if kind == "remove" {
		if reason := m.connectionRemoveReason(target); reason != "" {
			s.err = reason
			return nil
		}
		found := false
		for _, row := range s.rows {
			if row == target {
				found = true
			}
		}
		if !found {
			s.err = "Connection changed; refresh Connections"
			return nil
		}
	}
	if kind == "update" {
		if reason := m.connectionEditReason(target); reason != "" {
			s.err = reason
			return nil
		}
		found := false
		for _, row := range s.rows {
			if row == target {
				found = true
			}
		}
		if !found {
			s.err = "Connection changed; refresh Connections"
			return nil
		}
	}
	m.connectionGeneration++
	generation := m.connectionGeneration
	ctx, cancel := context.WithTimeout(m.sessionCtx, 20*time.Second)
	m.connectionCancel = cancel
	s.loading = true
	s.err = ""
	m.modalID++
	msgKind := kind
	if msgKind == "update" {
		msgKind = "edit"
	}
	return func() tea.Msg {
		defer cancel()
		if err := ctx.Err(); err != nil {
			return connectionResultMsg{kind: msgKind, generation: generation, connection: target, err: err}
		}
		var err error
		updated := target
		switch kind {
		case "create":
			_, err = backend.CreateConnection(ctx, input)
		case "update":
			updated, err = backend.UpdateConnection(ctx, target, input)
		default:
			err = backend.RemoveConnection(ctx, target)
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return connectionResultMsg{kind: msgKind, generation: generation, connection: updated, err: err}
	}
}
func (m *Model) connectionEditReason(c docker.Connection) string {
	if c.Name == "" || c.Identity == "" {
		return "Captured connection identity unavailable"
	}
	if c.Name == "default" {
		return "The default Docker context cannot be edited"
	}
	active := m.backend.(connectionProvider).ActiveConnection()
	if c.Name == active.Name || c.Identity == m.endpoint {
		return "App-active context: switch to Local first"
	}
	if c.Kind != "SSH" {
		if c.Disabled != "" {
			return c.Disabled
		}
		return "Only SSH connections can be edited"
	}
	if !docker.EditableConnectionName(c.Name) {
		// Portable-name contexts only: '+'-named contexts keep their definition.
		return "Context name cannot be edited"
	}
	return ""
}
func (m *Model) drawConnectionForm(c *canvas, px, py, pw, ph int) {
	s := m.connections
	if s.mode == "add" || s.mode == "edit" {
		title := "ADD SSH · public metadata only · Tab / Shift-Tab"
		labels := []string{"Name", "Host", "User (optional)", "Port (optional)"}
		if s.mode == "edit" {
			title = "EDIT SSH · name is fixed · Tab / Shift-Tab"
			labels = []string{"Name (fixed)", "Host", "User (optional)", "Port (optional)"}
		}
		c.put(px+2, py+1, pw-4, title, bright)
		for i, label := range labels {
			y := py + 3 + i*2
			style := inputStyle
			if s.focus == i {
				style = selectedStyle
			}
			c.put(px+2, y, pw-4, label, bright)
			view := lineView(s.values[i], s.cursors[i], pw-6, s.focus == i, false)
			if s.mode == "edit" && i == 0 {
				// Read-only name: never draws a caret.
				view = lineView(s.values[i], s.cursors[i], pw-6, false, false)
			}
			c.put(px+2, y+1, pw-4, view, style)
			c.region(px+2, y, pw-4, 2, hitRegion{id: "connection-field", index: i, token: m.modalID})
		}
		c.put(px+2, py+12, pw-4, "Existing SSH setup only; no passwords or private keys.", muted)
		if s.mode == "edit" {
			c.put(px+2, py+13, pw-4, "Name is fixed — context rename is not atomic.", muted)
		}
		if s.focus == 4 {
			c.focus = "connection-review"
		}
		if s.focus == 5 {
			c.focus = "connection-cancel"
		}
		c.button(px+2, py+ph-3, "Review", hitRegion{id: "connection-review", token: m.modalID})
		c.button(px+16, py+ph-3, "Cancel", hitRegion{id: "connection-cancel", token: m.modalID})
	} else {
		c.put(px+2, py+1, pw-4, strings.ToUpper(s.mode)+" · REVIEW / CONFIRM", bright)
		for i, line := range m.connectionReviewLines() {
			if i >= ph-6 {
				break
			}
			c.put(px+2, py+2+i, pw-4, line, slate)
		}
		if s.approved {
			c.focus = "connection-ok"
		} else {
			c.focus = "connection-cancel"
		}
		disabled := ""
		if !m.connectionConfirmationFits() {
			disabled = "Resize to show complete confirmation"
		}
		c.button(px+2, py+ph-3, "OK", hitRegion{id: "connection-ok", token: m.modalID, disabled: disabled})
		c.button(px+12, py+ph-3, "Cancel", hitRegion{id: "connection-cancel", token: m.modalID})
	}
	message := s.err
	if s.loading {
		message = "Working… cancellation does not imply rollback"
	}
	c.put(px+2, py+ph-4, pw-4, message, warning)
	c.put(px+2, py+ph-2, pw-4, "Tab / arrows focus · Enter chooses · Esc cancels", muted)
}
