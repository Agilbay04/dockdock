package tui

import (
	"context"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"dockdock/internal/safetext"
)

// Optional: ordinary resource backends do not need connection management.
type connectionProvider interface {
	Connections(context.Context) ([]docker.Connection, error)
	Connect(context.Context, docker.Connection) (docker.Docker, error)
	CreateConnection(context.Context, docker.SSHConnection) (docker.Connection, error)
	UpdateConnection(context.Context, docker.Connection, docker.SSHConnection) (docker.Connection, error)
	RemoveConnection(context.Context, docker.Connection) error
	ActiveConnection() docker.Connection
}

// Optional: minimal memory of the last successful server connection. Written
// only after a successful Connect (never on Test or failure).
type connectionMemory interface {
	LastConnection() (docker.LastConnection, bool)
	RememberConnection(context.Context, docker.Connection) error
	ForgetLastConnection(context.Context) error
}

type connectionMemoryMsg struct {
	generation uint64
	endpoint   string
	err        error
}

// Queue bounded, serialized history I/O outside Update. A newer session
// cancels older work; delayed commands cannot overwrite its memory.
func (m *Model) rememberActive(c docker.Connection) tea.Cmd {
	return m.connectionMemoryCommand(c, false)
}
func (m *Model) connectionMemoryCommand(c docker.Connection, forget bool) tea.Cmd {
	mem, ok := m.backend.(connectionMemory)
	if !ok {
		return nil
	}
	if m.memoryCancel != nil {
		m.memoryCancel()
	}
	m.memoryGeneration++
	generation := m.memoryGeneration
	ctx, cancel := context.WithTimeout(m.sessionCtx, 5*time.Second)
	m.memoryCancel = cancel
	endpoint := c.Identity
	if forget {
		endpoint = m.endpoint
	}
	if m.memoryGate == nil {
		m.memoryGate = make(chan struct{}, 1)
	}
	gate := m.memoryGate
	return func() tea.Msg {
		defer cancel()
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return connectionMemoryMsg{generation: generation, endpoint: endpoint, err: ctx.Err()}
		}
		err := ctx.Err()
		if err == nil {
			if forget {
				err = mem.ForgetLastConnection(ctx)
			} else {
				err = mem.RememberConnection(ctx, c)
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return connectionMemoryMsg{generation: generation, endpoint: endpoint, err: err}
	}
}
func (m *Model) connectionMemoryResult(msg connectionMemoryMsg) {
	if m.closed || msg.generation != m.memoryGeneration || msg.endpoint != m.endpoint {
		return
	}
	m.memoryCancel = nil
	if msg.err != nil {
		m.status = "Could not update remembered connection; current session unchanged"
	}
}

type connectionsState struct {
	mode                    string
	values                  [4]string
	cursors                 [4]int
	input                   docker.SSHConnection
	target                  docker.Connection
	approved                bool
	rows                    []docker.Connection
	selected, offset, focus int
	loading                 bool
	follow                  string
	err                     string
}
type connectionsMsg struct {
	generation uint64
	rows       []docker.Connection
	err        error
}
type connectionResultMsg struct {
	generation uint64
	kind       string
	connection docker.Connection
	next       docker.Docker
	err        error
}

func (m *Model) connectionRequest(kind string) tea.Cmd {
	s := m.connections
	if s == nil {
		return nil
	}
	if reason := m.connectionActionReason(kind); reason != "" {
		s.err = reason
		return nil
	}
	target := s.rows[s.selected]
	backend := m.backend.(connectionProvider)
	m.connectionGeneration++
	gen := m.connectionGeneration
	ctx, cancel := context.WithTimeout(m.sessionCtx, 20*time.Second)
	m.connectionCancel = cancel
	s.loading = true
	s.err = ""
	m.modalID++
	return func() tea.Msg {
		defer cancel()
		if err := ctx.Err(); err != nil {
			return connectionResultMsg{generation: gen, kind: kind, connection: target, err: err}
		}
		next, err := backend.Connect(ctx, target)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return connectionResultMsg{generation: gen, kind: kind, connection: target, next: next, err: err}
	}
}
func (m *Model) connectionResult(msg connectionResultMsg) tea.Cmd {
	if msg.kind == "startup-connect" {
		return m.startupConnectResult(msg)
	}
	if m.connections == nil || !m.connections.loading || msg.generation != m.connectionGeneration {
		return nil
	}
	m.connections.loading = false
	m.connectionCancel = nil
	m.modalID++
	if msg.err != nil {
		m.connections.err = docker.CleanError(msg.err.Error())
		return nil
	}
	if msg.kind == "test" {
		m.connections.err = "Test succeeded; app endpoint unchanged"
		return nil
	}
	if msg.kind == "create" || msg.kind == "remove" || msg.kind == "edit" {
		m.connections.mode = ""
		m.connections.focus = 0
		if msg.kind == "edit" {
			// Selection follows the refreshed identity of the edited row.
			m.connections.follow = msg.connection.Identity
		}
		return m.listConnections()
	}
	return m.applyConnection(msg)
}

// applyConnection switches the session to a verified connected endpoint and
// records the minimal last-server memory on successful Connect only. The
// memory command captures the requesting backend (same state directory) before
// the switch; its filesystem work runs asynchronously with ordered publication.
func (m *Model) applyConnection(msg connectionResultMsg) tea.Cmd {
	m.closeStartup()
	active := msg.next.ActiveConnection()
	memory := m.rememberActive(active)
	m.endpointCancel()
	if closer, ok := m.backend.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	m.resetHostMetrics()
	m.ctx, m.endpointCancel = context.WithCancel(m.sessionCtx)
	m.backend = msg.next
	m.endpoint = active.Identity
	m.banner = safetext.OneLine(msg.next.Endpoint.Banner())
	m.transport = safetext.OneLine(active.Kind)
	for i := range m.rows {
		if m.listCancel[i] != nil {
			m.listCancel[i]()
			m.listCancel[i] = nil
		}
		m.loaded[i] = false
		m.completedAt[i] = time.Time{}
		m.loadFailures[i] = 0
		m.enriching[i] = false
		m.rows[i] = nil
		m.selected[i] = ""
		m.filter[i] = ""
		m.filterCursor[i] = 0
		m.loading[i] = false
		m.refreshAfter[i] = false
		m.listErrors[i] = ""
		m.finishRead(docker.Section(i))
		m.generation[i]++
	}
	m.closePane()
	m.closeSource()
	m.opGeneration++
	m.modalID++
	m.pending = nil
	m.pendingOp = nil
	m.form = nil
	m.formBackup = nil
	m.menu = false
	m.menuIndex = 0
	m.hover = ""
	m.busy = false
	m.preparing = false
	m.filtering = false
	m.confirmOK = false
	if m.opCancel != nil {
		m.opCancel()
		m.opCancel = nil
	}
	m.closeConnections()
	m.status = "Connected · " + m.banner
	return tea.Batch(m.refresh(m.section), memory, m.sampleHostMetrics())
}

func (m *Model) openConnections() tea.Cmd {
	if reason := m.connectionBlockReason(); reason != "" {
		m.status = reason
		return nil
	}
	if m.source != nil {
		if m.source.dirty() {
			m.requestSourceClose()
		} else {
			m.source.err = "Close Source explicitly before Connections"
		}
		return nil
	}
	if _, ok := m.backend.(connectionProvider); !ok {
		m.status = "Connections backend unavailable"
		return nil
	}
	m.filtering = false
	m.closePane()
	m.modalID++
	m.invalidateStartupProbe()
	m.connections = &connectionsState{}
	return m.listConnections()
}
func (m *Model) closeConnections() {
	if s := m.connections; s != nil && s.loading && (s.mode == "create" || s.mode == "remove" || s.mode == "update") {
		m.status = "Cancellation requested; metadata outcome may be uncertain. Reopen Connections to refresh."
	}
	if m.connectionCancel != nil {
		m.connectionCancel()
		m.connectionCancel = nil
	}
	m.connectionGeneration++
	m.connections = nil
	m.modalID++
}
func (m *Model) listConnections() tea.Cmd {
	s := m.connections
	if s == nil || s.loading {
		return nil
	}
	m.connectionGeneration++
	generation := m.connectionGeneration
	ctx, cancel := context.WithTimeout(m.sessionCtx, 20*time.Second)
	m.connectionCancel = cancel
	s.loading = true
	s.err = ""
	m.modalID++
	backend := m.backend.(connectionProvider)
	return func() tea.Msg {
		defer cancel()
		if err := ctx.Err(); err != nil {
			return connectionsMsg{generation: generation, err: err}
		}
		rows, err := backend.Connections(ctx)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return connectionsMsg{generation: generation, rows: rows, err: err}
	}
}
func (m *Model) connectionsResult(msg connectionsMsg) {
	if m.connections == nil || !m.connections.loading || msg.generation != m.connectionGeneration {
		return
	}
	s := m.connections
	s.loading = false
	m.connectionCancel = nil
	m.modalID++
	if msg.err != nil {
		s.err = docker.CleanError(msg.err.Error())
		return
	}
	identity := ""
	if s.follow != "" {
		identity, s.follow = s.follow, ""
	} else if s.selected >= 0 && s.selected < len(s.rows) {
		identity = s.rows[s.selected].Identity
	}
	s.rows = append([]docker.Connection(nil), msg.rows...)
	s.selected = 0
	for i, row := range s.rows {
		if row.Identity == identity {
			s.selected = i
			break
		}
	}
	m.modalID++
}
func (m *Model) connectionsKey(k string) tea.Cmd {
	if k == "ctrl+c" {
		m.Close()
		return tea.Quit
	}
	if (m.width < 76 || m.height < 22) && k != "esc" {
		return nil
	}
	if m.connections.mode != "" {
		return m.connectionFormKey(k, "")
	}
	switch k {
	case "esc":
		m.closeConnections()
	case "r":
		return m.listConnections()
	case "tab":
		m.connections.focus = (m.connections.focus + 1) % 8
	case "shift+tab":
		m.connections.focus = (m.connections.focus + 7) % 8
	case "down", "j":
		m.moveConnection(1)
	case "up", "k":
		m.moveConnection(-1)
	case "home":
		m.moveConnection(-len(m.connections.rows))
	case "end":
		m.moveConnection(len(m.connections.rows))
	case "pgdown":
		m.moveConnection(max(1, m.height-13))
	case "pgup":
		m.moveConnection(-max(1, m.height-13))
	case "enter":
		switch m.connections.focus {
		case 0, 2:
			return m.connectionRequest("connect")
		case 1:
			return m.connectionRequest("test")
		case 3:
			m.startConnectionAdd()
		case 4:
			m.startConnectionEdit()
		case 5:
			m.startConnectionRemove()
		case 6:
			return m.listConnections()
		case 7:
			m.closeConnections()
		}
	}
	return nil
}
func (m *Model) moveConnection(delta int) {
	s := m.connections
	if s == nil || s.loading || s.mode != "" {
		return
	}
	selected := min(max(s.selected+delta, 0), max(0, len(s.rows)-1))
	if selected == s.selected {
		// Identical views retain their rendered mouse callback. Keep its
		// token valid when boundary navigation does not change the target.
		return
	}
	s.selected = selected
	m.modalID++
}
func (m *Model) connectionsClick(h hitRegion) tea.Cmd {
	if h.token != m.modalID {
		return nil
	}
	if m.connections.mode != "" {
		return m.connectionFormClick(h)
	}
	if h.id == "connections-add" {
		m.startConnectionAdd()
		return nil
	}
	if h.id == "connections-edit" {
		m.startConnectionEdit()
		return nil
	}
	if h.id == "connections-remove" {
		m.startConnectionRemove()
		return nil
	}
	switch h.id {
	case "connections-close":
		m.closeConnections()
	case "connections-refresh":
		return m.listConnections()
	case "connections-test":
		return m.connectionRequest("test")
	case "connections-connect":
		return m.connectionRequest("connect")
	case "connection-row":
		if !m.connections.loading && h.index >= 0 && h.index < len(m.connections.rows) {
			// Revalidate the rendered identity before treating a row click as
			// a no-op or selecting it. A replacement must invalidate old hits.
			identity := m.connections.rows[h.index].Identity
			if identity == "" || h.resource.Key != identity {
				m.modalID++
				return nil
			}
			if m.connections.selected == h.index && m.connections.focus == 0 {
				return nil
			}
			m.connections.selected = h.index
			m.connections.focus = 0
			m.modalID++
		}
	}
	return nil
}
func (m *Model) drawConnections(c *canvas) {
	s := m.connections
	c.hits = nil
	pw, ph := min(100, c.w-4), c.h-4
	px, py := (c.w-pw)/2, 2
	for y := py; y < py+ph; y++ {
		c.put(px, y, pw, "", slate)
	}
	c.box(px, py, pw, ph, "CONNECTIONS")
	if s.mode != "" {
		m.drawConnectionForm(c, px, py, pw, ph)
		return
	}
	active := m.backend.(connectionProvider).ActiveConnection()
	c.put(px+2, py+1, pw-4, "App active: "+safetext.OneLine(active.Kind+" · "+active.Name+" · "+active.Address), bright)
	capacity := max(1, ph-9)
	s.offset = min(max(s.offset, s.selected-capacity+1), s.selected)
	for i := s.offset; i < len(s.rows) && i < s.offset+capacity; i++ {
		row := s.rows[i]
		style := slate
		if i == s.selected {
			style = selectedStyle
		}
		marker := ""
		if row.Identity == m.endpoint {
			marker += " [app]"
		}
		if row.Current {
			marker += " [CLI current]"
		}
		c.put(px+2, py+3+i-s.offset, pw-4, safetext.OneLine(row.Name+marker+" · "+row.Kind+" · "+row.Address), style)
		c.region(px+2, py+3+i-s.offset, pw-4, 1, hitRegion{id: "connection-row", index: i, token: m.modalID, resource: docker.Resource{Key: row.Identity}})
	}
	message := s.err
	if message == "" && s.selected >= 0 && s.selected < len(s.rows) {
		message = s.rows[s.selected].Disabled
	}
	if s.loading {
		message = "Loading…"
	}
	if !s.loading && len(s.rows) == 0 && message == "" {
		message = "No connections"
	}
	c.put(px+2, py+ph-5, pw-4, message, warning)
	// Two action rows keep every button visible and mouse-reachable at 76×22;
	// Tab order follows the visual order row by row.
	rows := [][]struct {
		label, id string
	}{
		{{"Test", "test"}, {"Connect", "connect"}, {"Add SSH", "add"}},
		{{"Edit", "edit"}, {"Remove", "remove"}, {"Refresh", "refresh"}, {"Close", "close"}},
	}
	stop := 1
	for r, row := range rows {
		x := px + 2
		for _, item := range row {
			if s.focus == stop {
				c.focus = "connections-" + item.id
			}
			c.button(x, py+ph-4+r, item.label, hitRegion{id: "connections-" + item.id, token: m.modalID, disabled: m.connectionActionReason(item.id)})
			x += len(item.label) + 5
			stop++
		}
	}
	c.put(px+2, py+ph-2, pw-4, fmt.Sprintf("↑↓ select · Tab buttons · r refresh · Esc close · %d connections", len(s.rows)), muted)
}

func (m *Model) wheelOwner() string {
	if m.startup != nil {
		return "startup"
	}
	if m.remote != nil {
		return "remote"
	}
	if m.connections != nil {
		return "connections"
	}
	if m.source != nil {
		return "source"
	}
	if m.form != nil || m.pending != nil || m.pendingOp != nil || m.menu {
		return "modal"
	}
	if m.pane.mode != "" {
		return "pane"
	}
	return "browse"
}
func (m *Model) connectionBlockReason() string {
	if m.closed {
		return "Application is closed"
	}
	if m.remote != nil {
		return "Close the remote Compose action before Connections"
	}
	if m.busy || m.preparing || m.pending != nil || m.pendingOp != nil || m.form != nil || m.formBackup != nil || m.menu {
		return "Close the current action before Connections"
	}
	return ""
}
func (m *Model) connectionEntryReason() string {
	if reason := m.connectionBlockReason(); reason != "" {
		return reason
	}
	if _, ok := m.backend.(connectionProvider); !ok {
		return "Connections backend unavailable"
	}
	return ""
}
func (m *Model) connectionActionReason(kind string) string {
	if kind == "close" {
		return ""
	}
	if reason := m.connectionBlockReason(); reason != "" {
		return reason
	}
	s := m.connections
	if s == nil {
		return "Connections is closed"
	}
	if s.loading {
		return "Connection request already in progress"
	}
	if m.width < 76 || m.height < 22 {
		return "Resize to at least 76×22"
	}
	if kind == "add" || kind == "refresh" {
		return ""
	}
	if s.selected < 0 || s.selected >= len(s.rows) {
		return "Select a connection first"
	}
	c := s.rows[s.selected]
	if kind == "remove" {
		return m.connectionRemoveReason(c)
	}
	if kind == "edit" {
		return m.connectionEditReason(c)
	}
	if c.Identity == "" {
		return "Captured connection identity unavailable"
	}
	if c.Disabled != "" {
		return c.Disabled
	}
	return ""
}
