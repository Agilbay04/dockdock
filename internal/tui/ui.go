package tui

import (
	"context"
	"fmt"
	"strings"

	"dockdock/internal/buildinfo"
	"dockdock/internal/docker"
	"dockdock/internal/safetext"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
)

type paneState struct {
	mode, content, title string
	resource             docker.Resource
	offset               int
	generation           uint64
	loading              bool
	cancel               context.CancelFunc
}

type paneMsg struct {
	generation uint64
	content    string
	err        error
}

func (m *Model) helpText() string {
	lines := []string{strings.ToUpper(m.section.String()) + " ACTIONS"}
	for _, b := range actionBindings(m.section) {
		lines = append(lines, fmt.Sprintf("  %-12s %s", b.key, b.label))
	}
	lines = append(lines, "  a            All Actions (mouse or keyboard)", "  F2           Connections (session-only endpoint)", "  g            Disk Usage (r refresh; p prune dangling Buildx cache)", "", "NAVIGATION")
	for _, s := range visualSections {
		lines = append(lines, fmt.Sprintf("  %-12d %s", visualNumber(s), s))
	}
	lines = append(lines,
		"  Tab / ⇧Tab  Next / previous section", "  ↑↓ / jk      Select row", "  /            Search; Enter accepts; Esc clears", "  Enter / r    Inspect / refresh", "  ? / Esc      Close help / pane", "  q / Ctrl+C   Quit (outside text inputs)", "", "INPUTS / CONFIRMATION", "  ← → Home End Move caret; insert / paste at caret", "  Backspace Del Remove whole grapheme; Ctrl+U clear", "  Tab / ⇧Tab  Fields / buttons; Enter uses focused button", "  OK / Cancel  Cancel is focused by default", "", "COMPOSE SOURCE", "  Source / e   Review ordered paths before Preview", "  Attach       Associate EXISTING local files only", "  Edit / e     Edit preview; Ctrl+S explicitly saves", "  Esc          Close; dirty text asks before discard", "", "HOST METRICS", "  Host CPU/RAM samples run independently every 5s.", "  --refresh-interval=0 stops resource polling only.", "  Failures back off to 60s; unsupported hosts stop.", "", "ABOUT DOCKDOCK", "  dockdock "+buildinfo.DisplayVersion, "  dockdock --about prints the supplied ASCII logo.", "", "SAFETY", "  Raw source / logs may contain secrets; opt-in only.", "  Save never runs Up, restart or build.", "  Force-removing resources is disabled; unused Buildx cache prune needs confirmation.")
	return strings.Join(lines, "\n")
}

func (m *Model) closePane() {
	m.modalID++
	if m.pane.cancel != nil {
		m.pane.cancel()
	}
	generation := m.pane.generation + 1
	m.pane = paneState{generation: generation}
}

func (m *Model) openPane(mode string) tea.Cmd {
	r := m.current()
	if m.pane.mode == mode && m.pane.resource.Target != "" {
		r = m.pane.resource
	}
	if mode == "disk" {
		r = docker.Resource{Kind: docker.DiskUsageSection}
	}
	if mode != "help" && mode != "disk" && !m.allowAction("view:"+mode, r) {
		return nil
	}
	if mode != "help" && mode != "disk" && r.Target == "" {
		m.status = "No selected resource"
		return nil
	}
	if (mode == "logs" || mode == "stats") && r.Kind != docker.Containers {
		m.status = "Logs/stats are only available for containers"
		return nil
	}
	m.closePane()
	m.pane.mode = mode
	m.pane.resource = r
	m.pane.title = mode + " · " + safetext.OneLine(r.Name)
	if mode == "disk" {
		m.pane.title = "Disk Usage · " + safetext.OneLine(m.banner)
	}
	if mode == "help" {
		m.pane.title = "Help"
		m.pane.content = m.helpText()
		return nil
	}
	m.pane.loading = true
	generation := m.pane.generation
	ctx, cancel := context.WithCancel(m.ctx)
	m.pane.cancel = cancel
	backend := m.backend
	return func() tea.Msg {
		var text string
		var err error
		switch mode {
		case "detail", "disk":
			text, err = backend.Detail(ctx, r)
		case "logs":
			text, err = backend.Logs(ctx, r)
		case "stats":
			text, err = backend.Stats(ctx, r)
		}
		if err == nil && (mode == "detail" || mode == "stats") {
			text = detailPresentation(r, text, mode == "stats")
		}
		return paneMsg{generation: generation, content: text, err: err}
	}
}

func (m *Model) paneKey(k string) tea.Cmd {
	switch k {
	case "esc", "?":
		m.closePane()
	case "j", "down":
		m.pane.offset = min(m.pane.offset+1, max(0, len(m.paneLines())-m.paneCapacity()))
	case "k", "up":
		m.pane.offset = max(0, m.pane.offset-1)
	case "pgdown":
		m.pane.offset = min(m.pane.offset+m.paneCapacity(), max(0, len(m.paneLines())-m.paneCapacity()))
	case "pgup":
		m.pane.offset = max(0, m.pane.offset-m.paneCapacity())
	case "home":
		m.pane.offset = 0
	case "end":
		m.pane.offset = max(0, len(m.paneLines())-m.paneCapacity())
	case "r":
		if m.pane.mode != "help" && !m.pane.loading {
			return m.openPane(m.pane.mode)
		}
	case "p":
		if m.pane.mode == "disk" && !m.pane.loading {
			return m.prepareDraft(docker.Draft{Kind: "builder.cache.prune", Endpoint: m.endpoint})
		}
	}
	return nil
}

func clip(s string, width int) string { return lipgloss.NewStyle().MaxWidth(max(1, width)).Render(s) }

func wrap(s string, width int) []string {
	return strings.Split(lipgloss.NewStyle().Width(max(1, width)).Render(safetext.Safe(s)), "\n")
}

func (m *Model) paneLines() []string {
	w := m.width - 2
	if m.width >= 76 && m.height >= 22 {
		w = min(96, m.width-6) - 6
	}
	if m.pane.mode == "detail" || m.pane.mode == "stats" {
		var lines []string
		for _, line := range strings.Split(m.pane.content, "\n") {
			if strings.HasPrefix(line, "  ") && w > 4 {
				for i, part := range wrap(strings.TrimPrefix(line, "  "), w-4) {
					indent := "  "
					if i > 0 {
						indent = "    "
					}
					lines = append(lines, indent+part)
				}
			} else {
				lines = append(lines, wrap(line, max(1, w))...)
			}
		}
		return lines
	}
	return wrap(m.pane.content, max(1, w))
}

func (m *Model) paneCapacity() int {
	if m.width >= 76 && m.height >= 22 {
		return max(1, m.height-13)
	}
	return max(1, m.height-7)
}

func (m *Model) confirmationLines() []string {
	a := *m.pending
	choice := "Cancel"
	if m.confirmOK {
		choice = "OK"
	}
	return wrap(fmt.Sprintf("CONFIRM %s\nContext: %s\nName/reference: %s\nID: %s\nFocused: %s · Tab / arrows select · Enter chooses · Escape cancels", a.Verb, m.banner, a.Resource.Name, a.Resource.ID, choice), m.confirmWidth())
}

func (m *Model) legacyView() tea.View {
	width, height := max(1, m.width), max(1, m.height)
	var lines []string
	if width < 36 || height < 10 {
		lines = wrap("Terminal too small: resize to at least 36×10. q quits.", width)
	} else {
		accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#5fd7d7"))
		lines = append(lines, accent.Render("dockdock")+" · context: "+safetext.OneLine(m.banner))
		var tabs []string
		for _, s := range visualSections {
			label := fmt.Sprintf("%d %s", visualNumber(s), s)
			if s == m.section {
				label = "[" + label + "]"
			}
			tabs = append(tabs, label)
		}
		if width < 64 {
			lines = append(lines, fmt.Sprintf("[%d %s] · 1–5 / Tab", visualNumber(m.section), m.section))
		} else {
			lines = append(lines, strings.Join(tabs, "  "))
		}
		query := safetext.OneLine(m.filter[m.section])
		input := "Filter: " + query
		if m.filtering {
			input += "▏ (Enter accepts / Esc clears)"
		}
		lines = append(lines, input)
		bodyHeight := height - 6
		var body []string
		switch {
		case m.pending != nil:
			body = append(m.confirmationLines(), "[ OK ]    [ Cancel ]")
		case m.pane.mode != "":
			title := m.pane.title
			if m.pane.loading {
				title += " · loading…"
			}
			body = append(body, accent.Render(safetext.OneLine(title)))
			paneLines := m.paneLines()
			start := min(m.pane.offset, max(0, len(paneLines)-1))
			end := min(len(paneLines), start+max(0, bodyHeight-1))
			body = append(body, paneLines[start:end]...)
		default:
			rows := m.visible()
			if len(rows) == 0 {
				empty := m.emptyListText()
				body = append(body, empty)
			} else {
				index := m.index(rows)
				start := max(0, index-bodyHeight+1)
				end := min(len(rows), start+bodyHeight)
				for i := start; i < end; i++ {
					r := rows[i]
					marker := "  "
					if i == index {
						marker = "› "
					}
					line := marker + safetext.OneLine(r.Name)
					if r.State != "" {
						line += " · " + safetext.OneLine(r.State)
					}
					if width >= 64 {
						line += " · " + safetext.OneLine(r.Summary)
					}
					if i == index {
						line = accent.Render(line)
					}
					body = append(body, line)
				}
			}
		}
		body = body[:min(len(body), bodyHeight)]
		lines = append(lines, body...)
		for len(lines) < height-3 {
			lines = append(lines, "")
		}
		state := "Ready · " + m.refreshPolicyText()
		if m.manualRead[m.section] && m.loading[m.section] {
			state = "refreshing…"
		}
		if m.busy {
			state = "Action in progress…"
		}
		if m.status != "" {
			state += " · " + docker.CleanError(m.status)
		}
		if m.listErrors[m.section] != "" {
			state = "List error: " + docker.CleanError(m.listErrors[m.section])
		}
		lines = append(lines, state)
		if m.pending != nil {
			lines = append(lines, "Enter confirm · Esc cancel")
		} else if m.pane.mode != "" {
			lines = append(lines, "↑↓/jk scroll · PgUp/PgDn · r refresh · Esc close")
		} else {
			lines = append(lines, m.contextualActionBar())
		}
		lines = append(lines, "1–5/Tab section · / filter · ? help · q quit")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, line := range lines {
		lines[i] = clip(line, width)
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}
