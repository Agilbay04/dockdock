package tui

import (
	"fmt"
	"strconv"
	"strings"

	"dockdock/internal/buildinfo"
	"dockdock/internal/docker"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type hitRegion struct {
	x, y, w, h int
	id         string
	section    docker.Section
	resource   docker.Resource
	token      uint64
	disabled   string
	index      int
}

type clickMsg struct{ hit hitRegion }

type hoverMsg string

type wheelMsg struct {
	owner string
	token uint64
	delta int
	pane  bool
}

type canvas struct {
	wheelOwner string
	token      uint64
	w, h       int
	cells      []canvasCell
	styles     []lipgloss.Style
	hits       []hitRegion
	hover      string
	focus      string
}

var (
	slate         = lipgloss.NewStyle().Foreground(lipgloss.Color("#cbd5e1")).Background(lipgloss.Color("#0f172a"))
	muted         = slate.Foreground(lipgloss.Color("#94a3b8"))
	bright        = slate.Foreground(lipgloss.Color("#67e8f9")).Bold(true)
	selectedStyle = slate.Background(lipgloss.Color("#164e63")).Foreground(lipgloss.Color("#ecfeff"))
	inputStyle    = slate.Background(lipgloss.Color("#111e31"))
	warning       = slate.Foreground(lipgloss.Color("#fbbf24"))
	danger        = slate.Foreground(lipgloss.Color("#fca5a5"))
	activeStyle   = slate.Foreground(lipgloss.Color("#4ade80"))
)

func (c *canvas) box(x, y, w, h int, title string) {
	if w < 3 || h < 3 {
		return
	}
	c.put(x, y, w, "╭"+strings.Repeat("─", w-2)+"╮", muted)
	c.put(x+2, y, w-4, " "+title+" ", bright)
	for yy := y + 1; yy < y+h-1; yy++ {
		c.put(x, yy, 1, "│", muted)
		c.put(x+w-1, yy, 1, "│", muted)
	}
	c.put(x, y+h-1, w, "╰"+strings.Repeat("─", w-2)+"╯", muted)
}

func (c *canvas) button(x, y int, label string, hit hitRegion) {
	w := ansi.StringWidth(label) + 4
	if x+w > c.w {
		return
	}
	hit.x = x
	hit.y = y
	hit.w = w
	hit.h = 1
	style := bright
	if c.focus == hit.id {
		style = selectedStyle.Bold(true)
	}
	if hit.disabled != "" {
		style = muted
		if c.focus == hit.id {
			style = style.Background(selectedStyle.GetBackground())
		}
	}
	if c.hover == hit.id && c.focus != hit.id && hit.disabled == "" {
		style = bright.Underline(true)
	}
	c.put(x, y, w, "[ "+label+" ]", style)
	c.hits = append(c.hits, hit)
}

func (c *canvas) region(x, y, w, h int, hit hitRegion) {
	hit.x = x
	hit.y = y
	hit.w = w
	hit.h = h
	c.hits = append(c.hits, hit)
}

func (c *canvas) view(pane bool) tea.View {
	hits := append([]hitRegion{}, c.hits...)
	token := c.token
	owner := c.wheelOwner
	v := tea.NewView(c.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	v.OnMouse = func(event tea.MouseMsg) tea.Cmd {
		mouse := event.Mouse()
		if _, ok := event.(tea.MouseWheelMsg); ok {
			delta := 1
			if mouse.Button == tea.MouseWheelUp {
				delta = -1
			}
			return func() tea.Msg { return wheelMsg{owner: owner, token: token, delta: delta, pane: pane} }
		}
		var found *hitRegion
		for i := len(hits) - 1; i >= 0; i-- {
			h := hits[i]
			if mouse.X >= h.x && mouse.X < h.x+h.w && mouse.Y >= h.y && mouse.Y < h.y+h.h {
				found = &h
				break
			}
		}
		if _, ok := event.(tea.MouseMotionMsg); ok {
			id := ""
			if found != nil {
				id = found.id
			}
			return func() tea.Msg { return hoverMsg(id) }
		}
		if _, ok := event.(tea.MouseClickMsg); !ok || mouse.Button != tea.MouseLeft || found == nil {
			return nil
		}
		h := *found
		return func() tea.Msg { return clickMsg{hit: h} }
	}
	return v
}

func (m *Model) cancelJob() {
	if m.opCancel == nil {
		return
	}
	m.opCancel()
	m.status = "Cancellation requested; daemon rollback is NOT guaranteed"
	if m.preparing {
		m.preparing = false
		m.busy = false
		m.opGeneration++
		m.form = m.formBackup
		m.formBackup = nil
		m.modalID++
		if m.form != nil {
			m.form.error = m.status
		}
	}
}

func (m *Model) hasRenderedResource(r docker.Resource, s docker.Section) bool {
	if s < docker.Containers || s > docker.Compose || r.Kind != s {
		return false
	}
	for _, current := range m.rows[s] {
		if current.Key == r.Key && current.ID == r.ID && current.Target == r.Target && current.Name == r.Name && docker.SameProject(current.Project, r.Project) {
			return true
		}
	}
	return false
}

func (m *Model) mouseClick(h hitRegion) tea.Cmd {
	if m.startup != nil {
		return m.startupClick(h)
	}
	if m.remote != nil {
		return m.remoteComposeClick(h)
	}
	if m.connections != nil {
		return m.connectionsClick(h)
	}
	if m.source != nil {
		return m.sourceClick(h)
	}
	if h.disabled != "" {
		m.status = h.disabled
		return nil
	}
	if m.form != nil {
		if h.token != m.modalID {
			return nil
		}
		switch {
		case h.id == "form-cancel":
			m.form = nil
			m.modalID++
		case h.id == "form-review":
			f := m.form
			return m.prepareDraft(docker.Draft{Kind: f.spec.kind, Resource: f.resource, Values: f.values, Endpoint: m.endpoint})
		case strings.HasPrefix(h.id, "field:"):
			i, err := strconv.Atoi(strings.TrimPrefix(h.id, "field:"))
			if err == nil && i >= 0 && i < len(m.form.spec.fields) {
				m.form.focus = i
				f := m.form.spec.fields[i]
				if f.checkbox || len(f.choices) > 0 {
					return m.formKey("space", "")
				}
			}
		}
		return nil
	}
	if m.pendingOp != nil {
		if h.token != m.modalID {
			return nil
		}
		switch h.id {
		case "op-confirm":
			return m.submitOperation(true)
		case "op-cancel":
			m.pendingOp = nil
			m.modalID++
		}
		return nil
	}
	if m.pending != nil {
		if h.token != m.modalID {
			return nil
		}
		switch h.id {
		case "confirm":
			if !m.hasRenderedResource(m.pending.Resource, m.pending.Resource.Kind) {
				m.status = "Confirmed target changed/disappeared; cancel and select again"
				return nil
			}
			m.confirmOK = true
			return m.confirmKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "cancel":
			m.pending = nil
			m.modalID++
		}
		return nil
	}
	if h.token != m.modalID {
		return nil
	}
	if h.id != "filter" {
		m.filtering = false
	}
	switch {
	case h.id == "cancel-job":
		m.cancelJob()
	case h.id == "menu-cancel":
		m.menu = false
		m.modalID++
	case h.id == "menu":
		m.menu = true
		m.menuIndex = 0
		m.modalID++
	case h.id == "new":
		for _, spec := range specs(m.section) {
			if !spec.target {
				return m.openOperation(spec, docker.Resource{})
			}
		}
	case strings.HasPrefix(h.id, "op:"):
		for _, spec := range specs(m.section) {
			if spec.kind == strings.TrimPrefix(h.id, "op:") {
				if spec.target && (m.current().Key != h.resource.Key || !m.hasRenderedResource(h.resource, h.section)) {
					m.status = "Target changed; reopen Actions"
					return nil
				}
				return m.openOperation(spec, h.resource)
			}
		}
	case h.id == "select":
		if h.section != m.section || !m.hasRenderedResource(h.resource, h.section) {
			m.status = "Resource changed; select it again"
			return nil
		}
		m.selected[m.section] = h.resource.Key
	case h.id == "section":
		m.closePane()
		return m.visitSection(h.section)
	case h.id == "source":
		if h.section != m.section || !m.allowAction("local:compose.source", h.resource) {
			return nil
		}
		if h.resource.Key != m.current().Key || !m.hasRenderedResource(h.resource, h.section) {
			m.status = "Source selection changed; reselect project"
			return nil
		}
		return m.openSource()
	case h.id == "filter":
		m.filtering = true
		m.filterCursor[m.section] = len([]rune(m.filter[m.section]))
	case h.id == "refresh":
		if m.pane.mode != "" {
			return m.openPane(m.pane.mode)
		}
		return m.manualRefresh(m.section)
	case h.id == "help":
		return m.openPane("help")
	case h.id == "connections":
		return m.openConnections()
	case h.id == "disk":
		return m.openPane("disk")
	case h.id == "pane-page-up":
		if m.pane.mode != "" && !m.pane.loading {
			return m.paneKey("pgup")
		}
	case h.id == "pane-page-down":
		if m.pane.mode != "" && !m.pane.loading {
			return m.paneKey("pgdown")
		}
	case h.id == "pane-refresh":
		if m.pane.mode == "disk" && !m.pane.loading {
			return m.openPane("disk")
		}
	case h.id == "disk-prune":
		if m.pane.mode == "disk" && !m.pane.loading {
			return m.prepareDraft(docker.Draft{Kind: "builder.cache.prune", Endpoint: m.endpoint})
		}
	case h.id == "close":
		m.closePane()
	case strings.HasPrefix(h.id, "action:"):
		if h.section != m.section || !m.allowAction("legacy:"+strings.TrimPrefix(h.id, "action:"), h.resource) {
			return nil
		}
		if m.busy {
			m.status = "An action is already running"
			return nil
		}
		if h.resource.Key != m.current().Key || !m.hasRenderedResource(h.resource, h.section) {
			m.status = "Selection changed; choose the action again"
			return nil
		}
		m.ask(strings.TrimPrefix(h.id, "action:"))
	case strings.HasPrefix(h.id, "view:"):
		if h.section != m.section || !m.allowAction(h.id, h.resource) {
			return nil
		}
		if h.resource.Key != m.current().Key {
			return nil
		}
		return m.openPane(strings.TrimPrefix(h.id, "view:"))
	}
	return nil
}

func (m *Model) View() tea.View {
	if m.width < 76 || m.height < 22 {
		if m.connections != nil || m.source != nil || m.form != nil || m.menu || m.pendingOp != nil || m.startup != nil || m.remote != nil {
			v := tea.NewView(strings.Join(wrap("Resize to at least 76×22 for forms/editor/confirmation. Esc cancels; dirty editor text is retained.", m.width)[:min(len(wrap("Resize to at least 76×22 for forms/editor/confirmation. Esc cancels; dirty editor text is retained.", m.width)), max(1, m.height))], "\n"))
			v.AltScreen = true
			return v
		}
		v := m.legacyView()
		v.MouseMode = tea.MouseModeCellMotion
		return v
	}
	c := newCanvas(m.width, m.height)
	c.token = m.modalID
	c.wheelOwner = m.wheelOwner()
	c.hover = m.hover
	w, h := c.w, c.h
	sidebar := 19
	mainX := sidebar + 1
	mainW := w - mainX - 1
	state := "CONNECTED"
	style := bright
	if m.listErrors[m.section] != "" {
		state = "UNAVAILABLE"
		style = danger
	}
	if m.busy {
		state = "WORKING"
		style = warning
	}
	for y, line := range strings.Split(buildinfo.HeaderLogo, "\n") {
		c.put(1, y, buildinfo.HeaderLogoWidth, line, bright)
	}
	c.put(16, 0, w-32, "dockdock "+buildinfo.DisplayVersion, bright)
	endpointHeader := "context · " + m.banner
	if m.transport != "" {
		endpointHeader = m.transport + " · " + m.banner
	}
	c.put(16, 1, w-17, endpointHeader, slate)
	c.put(w-14, 0, 13, state, style)
	c.put(16, 2, w-17, m.hostMetricsText(), muted)
	c.box(1, 3, sidebar-1, h-5, "WORKSPACE")
	navStep := 3
	if h <= 24 {
		navStep = 2
	}
	for i, s := range visualSections {
		y := 5 + i*navStep
		label := fmt.Sprintf("%d  %s", visualNumber(s), s)
		st := slate
		if m.section == s {
			st = selectedStyle
		}
		c.put(2, y, sidebar-3, label, st)
		c.put(2, y+1, sidebar-3, "", st)
		count := "? loaded"
		if m.loaded[s] {
			count = fmt.Sprintf("%d loaded", len(m.rows[s]))
		}
		c.put(5, y+1, sidebar-6, count, muted.Background(st.GetBackground()))
		c.region(2, y, sidebar-3, 2, hitRegion{id: "section", section: s, token: m.modalID})
	}
	c.button(2, h-6, "Connections", hitRegion{id: "connections", token: m.modalID, disabled: m.connectionEntryReason()})
	c.button(2, h-5, "Help", hitRegion{id: "help", token: m.modalID})
	c.button(2, h-4, "Disk Usage", hitRegion{id: "disk", token: m.modalID})
	c.put(mainX, 3, mainW, m.section.String()+" / OPERATE", bright)
	if m.busy {
		c.button(w-18, 3, "Cancel job", hitRegion{id: "cancel-job", token: m.modalID})
	}
	searchLabel := "⌕ Search: " + lineView(m.filter[m.section], m.filterCursor[m.section], mainW-28, m.filtering, false)
	searchStyle := muted
	if m.filtering {
		searchLabel += " [SEARCH FOCUS]"
		searchStyle = bright
	} else {
		searchLabel += " [BROWSE FOCUS]"
	}
	c.put(mainX, 5, mainW, searchLabel, searchStyle)
	c.region(mainX, 5, mainW, 1, hitRegion{id: "filter", token: m.modalID})
	r := m.current()
	x := mainX
	newLabel := "Create"
	if m.section == docker.Images {
		newLabel = "Pull"
	}
	buttons := []struct{ label, id string }{{"Actions", "menu"}, {"Inspect", "view:detail"}, {"Refresh", "refresh"}}
	if m.section != docker.Containers && m.section != docker.Compose {
		buttons = append([]struct{ label, id string }{{newLabel, "new"}}, buttons...)
	}
	if m.section == docker.Containers {
		buttons = append(buttons, struct{ label, id string }{"Start", "action:start"}, struct{ label, id string }{"Stop", "action:stop"})
	}
	if m.section == docker.Compose {
		buttons = []struct{ label, id string }{{"Actions", "menu"}, {"Unregister", "op:compose.unregister"}, {"Create Compose", "op:compose.create"}, {"Attach directory", "op:compose.local.attach"}, {"Source", "source"}, {"Up", "op:compose.up"}, {"Down", "op:compose.down"}, {"Refresh", "refresh"}}
	}
	for _, b := range buttons {
		if x+len(b.label)+4 > w-1 {
			break
		}
		disabled := m.toolbarAvailability(b.id, r)
		c.button(x, 7, b.label, hitRegion{id: b.id, section: m.section, resource: r, token: m.modalID, disabled: disabled})
		x += len(b.label) + 5
	}
	tableW := mainW
	detailX, detailW := 0, min(52, 32+max(0, w-112)/3)
	if w >= 112 {
		tableW = mainW - detailW - 1
		detailX = mainX + tableW + 1
	}
	tableH := h - 13
	if detailX == 0 {
		tableH -= min(12, max(3, tableH/3))
	}
	c.box(mainX, 9, tableW, tableH, "RESOURCES")
	nameW := max(10, tableW-19)
	header := "RESOURCE"
	rowHeight := 1
	if m.section == docker.Containers {
		header = "RESOURCE / HEALTH / PORTS"
		rowHeight = 2
	}
	if m.section == docker.Images {
		header = "RESOURCE / USAGE"
		rowHeight = 2
	}
	c.put(mainX+2, 10, nameW, header, muted)
	column := "STATE"
	switch m.section {
	case docker.Images:
		column = "SIZE"
	case docker.Volumes:
		column = "DRIVER"
	case docker.Networks:
		column = "DRIVER / SCOPE"
	case docker.Compose:
		column = "STATE / SOURCE"
	}
	c.put(mainX+nameW+2, 10, 14, column, muted)
	rows := m.visible()
	index := m.index(rows)
	capacity := max(1, (tableH-4)/rowHeight)
	start := max(0, index-capacity+1)
	end := min(len(rows), start+capacity)
	for i := start; i < end; i++ {
		item := rows[i]
		y := 12 + (i-start)*rowHeight
		st := slate
		if i == index {
			st = selectedStyle
		}
		for row := 0; row < rowHeight; row++ {
			c.put(mainX+1, y+row, tableW-2, "", st)
		}
		c.put(mainX+2, y, nameW, item.Name, st)
		value := item.State
		if value == "" {
			value = item.Summary
			if item.Kind == docker.Compose {
				value = "Unknown"
				if item.Project != nil {
					value = "Discovered"
					if item.Project.Registered {
						value = "Registered"
					}
				}
			}
		}
		stateStyle := st
		if item.Kind == docker.Containers {
			stateStyle = muted
			switch item.State {
			case "running", "paused", "restarting":
				stateStyle = activeStyle
			case "exited", "created", "dead":
				stateStyle = danger
			}
			stateStyle = stateStyle.Background(st.GetBackground())
			value = "● " + item.State
			if item.State == "" {
				value = "○ unknown"
			}
			c.put(mainX+2, y+1, tableW-4, containerSecondary(item, tableW-4, m.rowMeta[m.section]), st)
		}
		if item.Kind == docker.Images {
			c.put(mainX+2, y+1, tableW-4, imageRowText(item, m.rowMeta[m.section]), st)
		}
		c.put(mainX+nameW+2, y, 14, value, stateStyle)
		c.region(mainX+1, y, tableW-2, rowHeight, hitRegion{id: "select", section: m.section, resource: item, token: m.modalID})
	}
	if len(rows) == 0 {
		c.put(mainX+2, 12, tableW-4, m.emptyListText(), muted)
	}
	dx, dy, dw, dh := detailX, 9, detailW, tableH
	if detailX == 0 {
		dx = mainX
		dy = 9 + tableH
		dw = mainW
		dh = h - dy - 4
	}
	drawSelectedMeta(c, r, dx, dy, dw, dh, m.rowMeta[m.section])
	status := m.status
	if status == "" {
		status = "Select a resource · " + m.refreshPolicyText()
	}
	if m.manualRead[m.section] && m.loading[m.section] {
		status = "refreshing…"
	}
	if m.listErrors[m.section] != "" {
		status = m.listErrors[m.section]
	}
	c.put(mainX, h-3, mainW, status, muted)
	bar := wrap(m.contextualActionBar(), w-4)
	for i, line := range bar {
		if i >= 2 {
			break
		}
		c.put(2, h-2+i, w-4, line, bright)
	}
	if m.pane.mode != "" {
		c.hits = nil
		pw := min(96, w-6)
		px := (w - pw) / 2
		py := 4
		ph := h - 8
		c.box(px, py, pw, ph, strings.ToUpper(m.pane.title))
		for yy := py + 1; yy < py+ph-1; yy++ {
			c.put(px+1, yy, pw-2, "", slate)
		}
		lines := m.paneLines()
		if m.pane.loading {
			lines = []string{"Loading…"}
		}
		capacity := m.paneCapacity()
		start := min(m.pane.offset, max(0, len(lines)-capacity))
		for i := start; i < len(lines) && i-start < capacity; i++ {
			style := slate
			if (m.pane.mode == "help" || m.pane.mode == "detail" || m.pane.mode == "stats") && lines[i] != "" && !strings.HasPrefix(lines[i], " ") {
				style = bright
			}
			c.put(px+2, py+2+i-start, pw-6, lines[i], style)
		}
		thumbSize := capacity
		thumbTop := 0
		if len(lines) > capacity {
			thumbSize = max(1, capacity*capacity/len(lines))
			thumbTop = start * (capacity - thumbSize) / (len(lines) - capacity)
		}
		for row := 0; row < capacity; row++ {
			glyph, style := "┃", muted
			if row >= thumbTop && row < thumbTop+thumbSize {
				glyph = "█"
				if len(lines) > capacity {
					style = bright
				}
			}
			c.put(px+pw-3, py+2+row, 1, glyph, style)
			id := "pane-thumb"
			if row < thumbTop {
				id = "pane-page-up"
			} else if row >= thumbTop+thumbSize {
				id = "pane-page-down"
			}
			c.region(px+pw-3, py+2+row, 1, 1, hitRegion{id: id, token: m.modalID})
		}
		c.put(px+2, py+ph-3, pw-4, fmt.Sprintf("Scroll ↑↓ PgUp/PgDn Home/End · %d–%d / %d", start+1, min(len(lines), start+capacity), len(lines)), muted)
		c.button(px+pw-13, py+ph-2, "Close", hitRegion{id: "close", token: m.modalID})
		if m.pane.mode == "disk" {
			disabled := ""
			if m.pane.loading {
				disabled = "Disk usage is loading"
			}
			c.button(px+2, py+ph-2, "Refresh", hitRegion{id: "pane-refresh", token: m.modalID, disabled: disabled})
			c.button(px+17, py+ph-2, "Prune Builder Cache", hitRegion{id: "disk-prune", token: m.modalID, disabled: disabled})
		}
	}
	if m.pending != nil {
		c.hits = nil
		lines := m.confirmationLines()
		pw := min(100, w-6)
		ph := min(h-4, len(lines)+5)
		px, py := (w-pw)/2, (h-ph)/2
		c.box(px, py, pw, ph, "CONFIRM ACTION")
		for yy := py + 1; yy < py+ph-1; yy++ {
			c.put(px+1, yy, pw-2, "", slate)
		}
		for i, line := range lines {
			if i < ph-4 {
				c.put(px+2, py+1+i, pw-4, line, slate)
			}
		}
		if m.confirmOK {
			c.focus = "confirm"
		} else {
			c.focus = "cancel"
		}
		c.button(px+2, py+ph-2, "OK", hitRegion{id: "confirm", token: m.modalID})
		c.button(px+16, py+ph-2, "Cancel", hitRegion{id: "cancel", token: m.modalID})
	}
	if m.menu {
		m.drawMenu(c)
	}
	if m.form != nil {
		m.drawForm(c)
	}
	if m.pendingOp != nil {
		c.hits = nil
		lines := m.operationConfirmLines()
		pw := min(100, w-6)
		ph := min(h-4, len(lines)+5)
		px, py := (w-pw)/2, (h-ph)/2
		for yy := py; yy < py+ph; yy++ {
			c.put(px, yy, pw, "", slate)
		}
		c.box(px, py, pw, ph, "REVIEW / CONFIRM")
		for i, line := range lines {
			if i < ph-4 {
				c.put(px+2, py+1+i, pw-4, line, slate)
			}
		}
		if m.confirmOK {
			c.focus = "op-confirm"
		} else {
			c.focus = "op-cancel"
		}
		c.button(px+2, py+ph-2, "OK", hitRegion{id: "op-confirm", token: m.modalID})
		c.button(px+16, py+ph-2, "Cancel", hitRegion{id: "op-cancel", token: m.modalID})
	}
	if m.source != nil {
		m.drawSource(c)
	}
	if m.connections != nil {
		m.drawConnections(c)
	}
	if m.startup != nil {
		m.drawStartupPrompt(c)
	}
	if m.remote != nil {
		m.drawRemoteCompose(c)
	}
	return c.view(m.pane.mode != "")
}
