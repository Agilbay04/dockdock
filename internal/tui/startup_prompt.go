package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"dockdock/internal/safetext"
)

// startupState is the explicit "remember last server" dialog. It NEVER
// auto-connects: the default answer is No (Enter stays Local) and Esc is No.
type startupState struct {
	candidate docker.Connection
	loading   bool
	yes       bool
	err       string
}

type startupMsg struct {
	endpoint   string
	generation uint64
	candidate  docker.Connection
	ok         bool
	drop       bool // stale remembered state is silently dropped
}

// lastServerProbe offers the remembered SSH server only for an implicit Local
// default session. Explicit launch endpoints, Test and failed Connect never
// participate: the memory is written only after a successful Connect.
func (m *Model) lastServerProbe() tea.Cmd {
	if policy, ok := m.backend.(interface{ ShouldOfferLastConnection() bool }); ok && !policy.ShouldOfferLastConnection() {
		return nil
	}
	mem, ok := m.backend.(connectionMemory)
	if !ok {
		return nil
	}
	provider, ok := m.backend.(connectionProvider)
	if !ok {
		return nil
	}
	active := provider.ActiveConnection()
	if active.Kind != "Local" || active.Name != "default" {
		return nil
	}
	m.startupGeneration++
	generation := m.startupGeneration
	endpoint := active.Identity
	ctx, cancel := context.WithTimeout(m.sessionCtx, 20*time.Second)
	m.startupCancel = cancel
	return func() tea.Msg {
		defer cancel()
		last, exists := mem.LastConnection()
		if !exists || last.Name == "" || last.Identity == "" {
			return startupMsg{endpoint: endpoint, generation: generation}
		}
		if err := ctx.Err(); err != nil {
			return startupMsg{endpoint: endpoint, generation: generation}
		}
		rows, err := provider.Connections(ctx)
		if err != nil || ctx.Err() != nil {
			return startupMsg{endpoint: endpoint, generation: generation}
		}
		for _, row := range rows {
			if row.Name != last.Name {
				continue
			}
			if row.Kind == "SSH" && row.Disabled == "" && row.Identity == last.Identity {
				return startupMsg{endpoint: endpoint, generation: generation, candidate: row, ok: true}
			}
			if row.Identity != last.Identity {
				// Silently drop stale state instead of prompting.
				return startupMsg{endpoint: endpoint, generation: generation, drop: true}
			}
			return startupMsg{endpoint: endpoint, generation: generation}
		}
		return startupMsg{endpoint: endpoint, generation: generation}
	}
}

func (m *Model) startupProbeResult(msg startupMsg) tea.Cmd {
	provider, ok := m.backend.(connectionProvider)
	if !ok {
		return nil
	}
	active := provider.ActiveConnection()
	if msg.endpoint == "" || msg.endpoint != m.endpoint || msg.endpoint != active.Identity || active.Kind != "Local" || active.Name != "default" {
		return nil
	}
	if m.closed || msg.generation != m.startupGeneration {
		return nil
	}
	m.startupCancel = nil
	if m.remote != nil || m.connections != nil || m.source != nil || m.form != nil || m.formBackup != nil || m.menu || m.pending != nil || m.pendingOp != nil || m.busy || m.startup != nil {
		return nil
	}
	if msg.drop {
		return m.connectionMemoryCommand(docker.Connection{}, true)
	}
	if !msg.ok {
		return nil
	}
	m.startup = &startupState{candidate: msg.candidate}
	m.modalID++
	return nil
}

func (m *Model) startupPromptLines() []string {
	name, kind := "unknown", "SSH"
	if m.startup != nil {
		name = safetext.OneLine(m.startup.candidate.Name)
		kind = safetext.OneLine(m.startup.candidate.Kind)
	}
	return wrap("Last session: "+name+" ("+kind+"). Connect now?", min(100, m.width-4)-4)
}

// startupPromptFits refuses approval when the complete prompt cannot fit.
func (m *Model) startupPromptFits() bool {
	return m.width >= 76 && m.height >= 22 && len(m.startupPromptLines()) <= m.height-10
}

func (m *Model) startupKey(k string) tea.Cmd {
	s := m.startup
	if s == nil {
		return nil
	}
	if k == "ctrl+c" {
		m.Close()
		return tea.Quit
	}
	if s.loading {
		if k == "esc" {
			m.cancelStartupConnect()
		}
		return nil
	}
	switch k {
	case "esc":
		m.closeStartup()
	case "tab", "shift+tab", "left", "right", "up", "down":
		s.yes = !s.yes
		m.modalID++
	case "enter":
		if !s.yes {
			m.closeStartup()
			return nil
		}
		return m.startupConnect()
	}
	return nil
}

func (m *Model) startupClick(h hitRegion) tea.Cmd {
	s := m.startup
	if s == nil || h.token != m.modalID {
		return nil
	}
	if s.loading {
		if h.id == "startup-no" {
			m.cancelStartupConnect()
		}
		return nil
	}
	switch h.id {
	case "startup-yes":
		return m.startupConnect()
	case "startup-no":
		m.closeStartup()
	}
	return nil
}

func (m *Model) invalidateStartupProbe() {
	if m.startupCancel != nil {
		m.startupCancel()
		m.startupCancel = nil
	}
	m.startupGeneration++
}
func (m *Model) closeStartup() {
	m.invalidateStartupProbe()
	m.startup = nil
	m.modalID++
	m.status = "Staying on the Local default context"
}

func (m *Model) cancelStartupConnect() {
	if m.connectionCancel != nil {
		m.connectionCancel()
		m.connectionCancel = nil
	}
	m.connectionGeneration++
	m.closeStartup()
}

// startupConnect reuses the bounded Connect flow (timeout, cancel, stale and
// close guards) for the captured candidate only.
func (m *Model) startupConnect() tea.Cmd {
	s := m.startup
	if s == nil || s.loading {
		return nil
	}
	if reason := m.connectionBlockReason(); reason != "" {
		s.err = reason
		return nil
	}
	if !m.startupPromptFits() {
		s.err = "Resize to show complete confirmation"
		return nil
	}
	backend, ok := m.backend.(connectionProvider)
	if !ok {
		s.err = "Connections backend unavailable"
		return nil
	}
	target := s.candidate
	m.connectionGeneration++
	generation := m.connectionGeneration
	ctx, cancel := context.WithTimeout(m.sessionCtx, 20*time.Second)
	m.connectionCancel = cancel
	s.loading = true
	s.err = ""
	m.modalID++
	return func() tea.Msg {
		defer cancel()
		if err := ctx.Err(); err != nil {
			return connectionResultMsg{kind: "startup-connect", generation: generation, connection: target, err: err}
		}
		next, err := backend.Connect(ctx, target)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return connectionResultMsg{kind: "startup-connect", generation: generation, connection: target, next: next, err: err}
	}
}

func (m *Model) startupConnectResult(msg connectionResultMsg) tea.Cmd {
	if m.startup == nil || !m.startup.loading || msg.generation != m.connectionGeneration {
		return nil
	}
	m.startup.loading = false
	m.connectionCancel = nil
	m.modalID++
	if msg.err != nil {
		// Failure leaves the session Local with a generic error only.
		m.startup.err = docker.CleanError(msg.err.Error())
		return nil
	}
	m.startup = nil
	return m.applyConnection(msg)
}

func (m *Model) drawStartupPrompt(c *canvas) {
	s := m.startup
	c.hits = nil
	lines := m.startupPromptLines()
	pw := min(100, c.w-4)
	ph := min(c.h-4, len(lines)+5)
	px, py := (c.w-pw)/2, (c.h-ph)/2
	for yy := py; yy < py+ph; yy++ {
		c.put(px, yy, pw, "", slate)
	}
	c.box(px, py, pw, ph, "LAST SESSION")
	for i, line := range lines {
		if i < ph-4 {
			c.put(px+2, py+1+i, pw-4, line, slate)
		}
	}
	message := s.err
	if s.loading {
		message = "Connecting… Esc cancels"
	}
	c.put(px+2, py+ph-3, pw-4, message, warning)
	disabled := ""
	if s.loading {
		disabled = "Connection request already in progress"
	} else if !m.startupPromptFits() {
		disabled = "Resize to show complete confirmation"
	}
	if s.yes {
		c.focus = "startup-yes"
	} else {
		c.focus = "startup-no"
	}
	c.button(px+2, py+ph-2, "Yes", hitRegion{id: "startup-yes", token: m.modalID, disabled: disabled})
	c.button(px+12, py+ph-2, "No", hitRegion{id: "startup-no", token: m.modalID})
}
