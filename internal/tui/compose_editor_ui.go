package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"dockdock/internal/docker"
	"dockdock/internal/safetext"

	tea "charm.land/bubbletea/v2"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

type composeEditor struct {
	resource                                             docker.Resource
	project                                              docker.ComposeProject
	index                                                int
	picker, preview, loading, saving, discard, discardOK bool
	server                                               string // captured server label, never taken from a later session
	serverIdentity                                       string
	remote                                               bool // explicit remote mode: fetch/save over the pinned SSH target
	doc                                                  *docker.ComposeDocument
	text                                                 string
	cursor, focus, offset                                int // focus: text, Save/Edit, Cancel
	err                                                  string
	yamlText                                             string
	yamlLines                                            []yamlLine
}

func (e *composeEditor) sourceAvailability() string {
	if !e.remote {
		return docker.SourceAvailability(e.project, e.index)
	}
	if e.index < 0 || e.index >= len(e.project.Files) {
		return "No remote file selected"
	}
	return "REMOTE · server " + e.server + " · Remote path: " + safetext.OneLine(e.project.Files[e.index]) + " · Preview fetches over SSH; Save writes only this remote file."
}

func (e *composeEditor) dirty() bool { return e.doc != nil && (e.doc.New || e.text != e.doc.Text) }

type sourceMsg struct {
	remote     bool // actual backend channel used, never inferred from file paths
	generation uint64
	doc        *docker.ComposeDocument
	err        error
	save       bool
}

func (m *Model) openSource() tea.Cmd {
	if m.busy {
		return nil
	}
	r := m.current()
	if r.Kind != docker.Compose || r.Project == nil || r.Project.Endpoint != m.endpoint || !m.hasRenderedResource(r, docker.Compose) {
		m.status = "Select an existing Compose project before Source"
		return nil
	}
	if _, ok := m.backend.(docker.ComposeFileBackend); !ok && !m.remoteComposeCandidate(*r.Project) {
		m.status = "Local Compose file backend unavailable"
		return nil
	}
	p := *r.Project
	p.Files = append([]string{}, p.Files...)
	m.invalidateStartupProbe()
	m.filtering = false
	m.menu = false
	m.closePane()
	m.modalID++
	if m.remoteComposeCandidate(p) {
		// Explicit remote mode for SSH-endpoint projects without local
		// binding; never a silent fallback for local-authoritative sources.
		if _, ok := m.backend.(remoteComposeProvider); !ok {
			m.status = "Remote Compose backend unavailable"
			return nil
		}
		m.sourceGeneration++
		m.remote = &remoteComposeState{resource: r, project: p}
		return nil
	}
	m.sourceGeneration++
	m.source = &composeEditor{resource: r, project: p, picker: true, preview: true}
	return nil
}

func (m *Model) closeSource() { m.source = nil; m.sourceGeneration++; m.modalID++ }

func (m *Model) requestSourceClose() {
	e := m.source
	if e.saving {
		e.err = "Save is in progress; wait for its result before closing"
		return
	}
	if e.dirty() {
		e.discard = true
		e.discardOK = false
		m.modalID++
		return
	}
	m.closeSource()
}

func (m *Model) remoteSourceCurrent() bool {
	e := m.source
	if e == nil {
		return false
	}
	if !e.remote {
		return true
	}
	provider, ok := m.backend.(connectionProvider)
	return ok && m.endpoint == e.project.Endpoint && provider.ActiveConnection().Identity == e.serverIdentity && provider.ActiveConnection().Kind == "SSH"
}
func (m *Model) loadSource() tea.Cmd {
	e := m.source
	if !m.remoteSourceCurrent() {
		e.err = "REMOTE server " + e.server + ": endpoint changed; cancel and reopen"
		return nil
	}
	if e.loading || e.saving {
		return nil
	}
	if !m.hasRenderedResource(e.resource, docker.Compose) {
		e.err = "Project changed; cancel and reselect"
		return nil
	}
	e.loading = true
	e.err = ""
	m.sourceGeneration++
	generation := m.sourceGeneration
	backend, _ := m.backend.(docker.ComposeFileBackend)
	remote, hasRemote := m.backend.(remoteComposeProvider)
	isRemote := e.remote
	p, index := e.project, e.index
	ctx := m.ctx
	return func() tea.Msg {
		var doc *docker.ComposeDocument
		var err error
		switch {
		case isRemote && hasRemote:
			doc, err = remote.RemoteComposeOpen(ctx, p, index)
		case isRemote:
			err = errRemoteUnavailable
		case backend != nil:
			doc, err = backend.OpenComposeFile(ctx, p, index)
		default:
			err = errRemoteUnavailable
		}
		return sourceMsg{generation: generation, remote: isRemote, doc: doc, err: err}
	}
}

var errRemoteUnavailable = errors.New("requested Compose file backend unavailable")

func (m *Model) saveSource() tea.Cmd {
	e := m.source
	if !m.remoteSourceCurrent() {
		e.err = "REMOTE server " + e.server + ": endpoint changed; dirty text retained"
		return nil
	}
	if m.width < 76 || m.height < 22 {
		e.err = "Resize to show complete editor before Save"
		return nil
	}
	if e.doc == nil || e.preview || e.loading || e.saving {
		return nil
	}
	if !e.doc.New && !m.hasRenderedResource(e.resource, docker.Compose) {
		e.err = "Project source mapping changed; dirty text retained. Cancel and reopen"
		return nil
	}
	e.saving = true
	e.err = ""
	m.sourceGeneration++
	generation := m.sourceGeneration
	backend, _ := m.backend.(docker.ComposeFileBackend)
	remote, hasRemote := m.backend.(remoteComposeProvider)
	isRemote := e.remote
	captured, text, ctx := *e.doc, e.text, m.ctx
	return func() tea.Msg {
		var doc *docker.ComposeDocument
		var err error
		switch {
		case isRemote && hasRemote:
			doc, err = remote.RemoteComposeSave(ctx, captured, text)
		case isRemote:
			err = errRemoteUnavailable
		case backend != nil:
			doc, err = backend.SaveComposeFile(ctx, captured, text)
		default:
			err = errRemoteUnavailable
		}
		return sourceMsg{generation: generation, remote: isRemote, doc: doc, err: err, save: true}
	}
}

func (m *Model) sourceResult(msg sourceMsg) tea.Cmd {
	e := m.source
	if e == nil || msg.generation != m.sourceGeneration {
		return nil
	}
	e.loading = false
	e.saving = false
	if msg.remote != e.remote {
		e.err = "Compose source mode changed; text retained, cancel and reopen"
		return nil
	}
	if !m.remoteSourceCurrent() {
		e.err = "REMOTE server " + e.server + ": endpoint changed; text retained, cancel and reopen"
		return nil
	}
	if msg.err != nil {
		e.err = docker.CleanError(msg.err.Error())
		if e.remote {
			e.err = "REMOTE server " + e.server + ": " + e.err
		}
		return nil
	}
	if msg.doc == nil {
		e.err = "Compose file result unavailable; text retained"
		return nil
	}
	if e.remote {
		p, d := e.project, msg.doc
		if d.New || d.Index != e.index || e.index < 0 || e.index >= len(p.Files) || d.Path != p.Files[e.index] || d.Project.Name != p.Name || d.Project.Endpoint != p.Endpoint || d.Project.Directory != p.Directory || !slices.Equal(d.Project.Files, p.Files) {
			e.err = "REMOTE server " + e.server + ": file identity changed; text retained, cancel and reopen"
			return nil
		}
	}
	wasNew := e.doc != nil && e.doc.New
	e.doc = msg.doc
	if wasNew && msg.save {
		p := msg.doc.Project
		e.project = p
		r := docker.Resource{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p, State: "local source"}
		e.resource = r
		m.selected[docker.Compose] = r.Key
	}
	e.text = msg.doc.Text
	e.picker = false
	e.err = ""
	m.modalID++
	if msg.save {
		m.status = "Saved explicit local Compose file; no Docker mutation was run"
		if e.remote {
			m.status = "Saved REMOTE Compose file on server " + e.server + ": " + safetext.OneLine(e.doc.Path) + "; no Up/restart/build was run"
		}
		return m.postActionRefresh(docker.Compose)
	} else {
		e.cursor = 0
		e.offset = 0
		e.preview = true
	}
	return nil
}

func (e *composeEditor) insert(text string) {
	if e.preview || e.picker || e.saving || !utf8.ValidString(text) || len(e.text)+len(text) > docker.ComposeFileLimit {
		return
	}
	// Some terminals encode pasted line breaks as lone CR. Preserve existing
	// CRLF pairs and all indentation, but make lone CR visible as editor lines.
	if strings.ContainsRune(text, '\r') {
		text = strings.NewReplacer("\r\n", "\r\n", "\r", "\n").Replace(text)
	}
	r := []rune(e.text)
	e.cursor = snapGrapheme(e.text, min(e.cursor, len(r)), false)
	e.text = string(r[:e.cursor]) + text + string(r[e.cursor:])
	// A paste can join both neighboring clusters (for example, a ZWJ sequence).
	// Keep the insertion point on a valid boundary in the resulting text.
	e.cursor = snapGrapheme(e.text, e.cursor+len([]rune(text)), true)
}

func snapGrapheme(text string, cursor int, forward bool) int {
	cursor = min(max(cursor, 0), len([]rune(text)))
	boundaries := []int{0}
	it := graphemes.FromString(text)
	n := 0
	for it.Next() {
		n += utf8.RuneCountInString(it.Value())
		boundaries = append(boundaries, n)
	}
	previous := 0
	for _, boundary := range boundaries {
		if boundary == cursor {
			return boundary
		}
		if boundary > cursor {
			if forward {
				return boundary
			}
			return previous
		}
		previous = boundary
	}
	return n
}

func graphemeStep(text string, cursor, delta int) int {
	boundaries := []int{0}
	it := graphemes.FromString(text)
	n := 0
	for it.Next() {
		n += utf8.RuneCountInString(it.Value())
		boundaries = append(boundaries, n)
	}
	if delta < 0 {
		for i := len(boundaries) - 1; i >= 0; i-- {
			if boundaries[i] < cursor {
				return boundaries[i]
			}
		}
		return 0
	}
	for _, b := range boundaries {
		if b > cursor {
			return b
		}
	}
	return n
}

func (e *composeEditor) location() (int, int, int) {
	r := []rune(e.text)
	pos := snapGrapheme(e.text, e.cursor, false)
	start := pos
	for start > 0 && r[start-1] != '\n' && r[start-1] != '\r' {
		start--
	}
	end := pos
	for end < len(r) && r[end] != '\n' && r[end] != '\r' {
		end++
	}
	return start, end, pos - start
}

func (e *composeEditor) moveVertical(delta int) {
	r := []rune(e.text)
	start, end, col := e.location()
	if delta < 0 && start > 0 {
		previousEnd := start - 1
		if r[previousEnd] == '\n' && previousEnd > 0 && r[previousEnd-1] == '\r' {
			previousEnd--
		}
		previousStart := previousEnd
		for previousStart > 0 && r[previousStart-1] != '\n' && r[previousStart-1] != '\r' {
			previousStart--
		}
		e.cursor = previousStart + min(col, previousEnd-previousStart)
	}
	if delta > 0 && end < len(r) {
		nextStart := end
		if r[nextStart] == '\r' {
			nextStart++
		}
		if nextStart < len(r) && r[nextStart] == '\n' {
			nextStart++
		}
		nextEnd := nextStart
		for nextEnd < len(r) && r[nextEnd] != '\n' && r[nextEnd] != '\r' {
			nextEnd++
		}
		e.cursor = nextStart + min(col, nextEnd-nextStart)
	}
	// Vertical rune-column targets can land inside combining/emoji/CRLF clusters.
	// Snap toward the line start so subsequent edits never split one.
	e.cursor = snapGrapheme(e.text, e.cursor, false)
}

func (m *Model) sourceKey(k, text string) tea.Cmd {
	e := m.source
	if (m.width < 76 || m.height < 22) && k != "esc" {
		e.err = "Resize to show editor and confirmation before editing/saving/discarding"
		return nil
	}
	if e.discard {
		switch k {
		case "esc":
			e.discard = false
			m.modalID++
		case "tab", "shift+tab", "left", "right", "up", "down":
			e.discardOK = !e.discardOK
		case "enter":
			if e.discardOK {
				m.closeSource()
			} else {
				e.discard = false
				m.modalID++
			}
		}
		return nil
	}
	if k == "esc" {
		m.requestSourceClose()
		return nil
	}
	if e.loading || e.saving {
		return nil
	}
	if e.picker {
		pathLines := wrap(e.sourceAvailability(), max(1, m.width-10))
		switch k {
		case "up", "k":
			e.index = max(0, e.index-1)
			e.offset = 0
		case "down", "j":
			e.index = max(0, min(len(e.project.Files)-1, e.index+1))
			e.offset = 0
		case "pgdown":
			e.offset = min(max(0, len(pathLines)-2), e.offset+2)
		case "pgup":
			e.offset = max(0, e.offset-2)
		case "home":
			e.offset = 0
		case "end":
			e.offset = max(0, len(pathLines)-2)
		case "a":
			return m.attachSource()
		case "enter":
			if e.focus == 1 {
				return m.attachSource()
			}
			if e.focus == 2 {
				m.closeSource()
				return nil
			}
			return m.loadSource()
		case "tab":
			e.focus = (e.focus + 1) % 3
		case "shift+tab":
			e.focus = (e.focus + 2) % 3
		}
		return nil
	}
	if k == "tab" {
		e.focus = (e.focus + 1) % 3
		return nil
	}
	if k == "shift+tab" {
		e.focus = (e.focus + 2) % 3
		return nil
	}
	if e.preview {
		switch k {
		case "e":
			e.preview = false
			e.focus = 0
		case "enter":
			if e.focus == 1 {
				e.preview = false
				e.focus = 0
			}
			if e.focus == 2 {
				m.requestSourceClose()
			}
		case "j", "down":
			e.offset++
		case "k", "up":
			e.offset = max(0, e.offset-1)
		case "pgdown":
			e.offset += max(1, m.height-14)
		case "pgup":
			e.offset = max(0, e.offset-max(1, m.height-14))
		case "home":
			e.offset = 0
		case "end":
			e.offset = max(0, strings.Count(e.text, "\n")-max(1, m.height-15))
		}
		return nil
	}
	if k == "ctrl+s" {
		return m.saveSource()
	}
	if e.focus != 0 {
		switch k {
		case "left", "right":
			e.focus = 3 - e.focus
		case "enter":
			if e.focus == 1 {
				return m.saveSource()
			}
			m.requestSourceClose()
		}
		return nil
	}
	switch k {
	case "enter":
		e.insert("\n")
	case "left":
		e.cursor = graphemeStep(e.text, e.cursor, -1)
	case "right":
		e.cursor = graphemeStep(e.text, e.cursor, 1)
	case "up":
		e.moveVertical(-1)
	case "down":
		e.moveVertical(1)
	case "home":
		start, _, _ := e.location()
		e.cursor = start
	case "end":
		_, end, _ := e.location()
		e.cursor = end
	case "ctrl+home":
		e.cursor = 0
	case "ctrl+end":
		e.cursor = len([]rune(e.text))
	case "backspace":
		e.cursor = snapGrapheme(e.text, e.cursor, true)
		r := []rune(e.text)
		prev := graphemeStep(e.text, e.cursor, -1)
		e.text = string(r[:prev]) + string(r[e.cursor:])
		e.cursor = snapGrapheme(e.text, prev, false)
	case "delete":
		e.cursor = snapGrapheme(e.text, e.cursor, true)
		r := []rune(e.text)
		next := graphemeStep(e.text, e.cursor, 1)
		e.text = string(r[:e.cursor]) + string(r[next:])
		e.cursor = snapGrapheme(e.text, e.cursor, false)
	default:
		if k == "ctrl+i" {
			e.insert("	")
		} else {
			e.insert(text)
		}
	}
	return nil
}

func (m *Model) sourceClick(h hitRegion) tea.Cmd {
	if h.token != m.modalID {
		return nil
	}
	e := m.source
	if e.discard {
		switch h.id {
		case "discard-ok":
			m.closeSource()
		case "discard-cancel":
			e.discard = false
			m.modalID++
		}
		return nil
	}
	if h.id == "source-cancel" {
		m.requestSourceClose()
		return nil
	}
	if e.loading || e.saving {
		return nil
	}
	switch {
	case strings.HasPrefix(h.id, "source-file:"):
		index, err := strconv.Atoi(strings.TrimPrefix(h.id, "source-file:"))
		if err == nil && e.picker && index >= 0 && index < len(e.project.Files) {
			e.index = index
			e.offset = 0
			e.focus = 0
		}
	case h.id == "source-attach":
		return m.attachSource()
	case h.id == "source-preview":
		return m.loadSource()
	case h.id == "source-edit":
		e.preview = false
		e.focus = 0
	case h.id == "source-save":
		return m.saveSource()
	case h.id == "source-text":
		e.focus = 0
	}
	return nil
}

func (m *Model) drawSource(c *canvas) {
	e := m.source
	c.hits = nil
	pw, ph := c.w-6, c.h-4
	px, py := 3, 2
	for y := py; y < py+ph; y++ {
		c.put(px, y, pw, "", slate)
	}
	title := "RAW COMPOSE SOURCE · " + e.project.Name
	if e.picker {
		title = "SELECT EXISTING FILE · " + e.project.Name
	} else if !e.preview {
		title = "EDIT COMPOSE SOURCE · " + e.project.Name
		if e.dirty() {
			title += " · UNSAVED"
		}
	}
	if e.remote {
		title = "REMOTE · server " + e.server + " · " + title
	}
	c.box(px, py, pw, ph, title)
	if e.picker {
		hint := "Ordered local files · Preview may reveal secrets · a Attach existing · Tab buttons"
		if e.remote {
			hint = "Ordered remote files · server " + e.server + " · Preview may reveal secrets"
		}
		c.put(px+2, py+1, pw-4, hint, warning)
		capacity := max(1, ph-11)
		start := max(0, e.index-capacity+1)
		for i := start; i < len(e.project.Files) && i < start+capacity; i++ {
			style := slate
			if i == e.index {
				style = selectedStyle
			}
			id := fmt.Sprintf("source-file:%d", i)
			c.put(px+2, py+3+i-start, pw-4, fmt.Sprintf("%d  %s · %s", i+1, filepath.Base(e.project.Files[i]), e.project.Files[i]), style)
			c.region(px+2, py+3+i-start, pw-4, 1, hitRegion{id: id, token: m.modalID})
		}
		c.focus = []string{"source-preview", "source-attach", "source-cancel"}[e.focus]
		c.button(px+2, py+ph-2, "Preview", hitRegion{id: "source-preview", token: m.modalID})
		c.button(px+18, py+ph-2, "Attach existing", hitRegion{id: "source-attach", token: m.modalID})
		reason := wrap(e.sourceAvailability(), pw-4)
		startPath := min(e.offset, max(0, len(reason)-2))
		c.put(px+2, py+ph-7, pw-4, fmt.Sprintf("Focused: %s · %d/%d · Path PgUp/PgDn %d/%d", []string{"Preview", "Attach existing", "Cancel"}[e.focus], e.index+1, len(e.project.Files), startPath+1, len(reason)), bright)
		for i := startPath; i < len(reason) && i < startPath+2; i++ {
			c.put(px+2, py+ph-6+i-startPath, pw-4, reason[i], warning)
		}
	} else {
		c.put(px+2, py+1, pw-4, safetext.OneLine(e.doc.Path), muted)
		if e.remote {
			c.put(px+2, py+2, pw-4, "REMOTE · server "+e.server+" · Save only; no Up/restart/build", warning)
		}
		if e.doc.New {
			c.put(px+2, py+2, pw-4, "DRAFT: Nothing written until Save; discard leaves nothing", warning)
		}
		lines := e.highlightedLines()
		capacity := max(1, ph-9)
		row, col := 0, 0
		cursorCell := -1
		if !e.preview {
			r := []rune(e.text)
			cursor := min(e.cursor, len(r))
			row = strings.Count(string(r[:cursor]), "\n")
			_, _, column := e.location()
			col = column
			e.offset = min(max(e.offset, row-capacity+1), row)
			line := []rune(strings.Split(e.text, "\n")[row])
			column = min(column, len(line))
			cursorCell = yamlDisplayWidth(string(line[:column]))
		}
		horizontal := 0
		if !e.preview {
			horizontal = max(0, cursorCell-(pw-11))
		}
		start := min(e.offset, max(0, len(lines)-1))
		for i := start; i < len(lines) && i < start+capacity; i++ {
			c.put(px+2, py+3+i-start, 5, fmt.Sprintf("%4d", i+1), muted)
			caret := -1
			if !e.preview && e.focus == 0 && i == row {
				caret = cursorCell
			}
			c.yamlSourceLine(px+8, py+3+i-start, pw-10, horizontal, lines[i], caret)
		}
		c.region(px+8, py+3, pw-10, capacity, hitRegion{id: "source-text", token: m.modalID})
		label, id := "Save", "source-save"
		if e.preview {
			label, id = "Edit", "source-edit"
		}
		if e.focus == 1 {
			c.focus = id
		}
		if e.focus == 2 {
			c.focus = "source-cancel"
		}
		c.button(px+2, py+ph-2, label, hitRegion{id: id, token: m.modalID})
		hint := "PREVIEW · Focused: " + []string{"TEXT", "EDIT", "CANCEL"}[e.focus] + " · e Edit · ↑↓ scroll · Tab buttons · Esc close"
		if !e.preview {
			hint = fmt.Sprintf("Focused: %s · Ln %d Col %d · Ctrl+S Save · Tab buttons · Ctrl+I tab · Esc close", []string{"TEXT", "SAVE", "CANCEL"}[e.focus], row+1, col+1)
		}
		c.put(px+2, py+ph-5, pw-4, hint, muted)
	}
	cancelX := px + 18
	if e.picker {
		cancelX = px + 42
	}
	c.button(cancelX, py+ph-2, "Cancel", hitRegion{id: "source-cancel", token: m.modalID})
	status := e.err
	if e.loading {
		status = "Reading bounded local file…"
		if e.remote {
			status = "Reading bounded REMOTE file on server " + e.server + "…"
		}
	}
	if e.saving {
		status = "Saving local file… (does not run Up/restart/build)"
		if e.remote {
			status = "Saving REMOTE file on server " + e.server + "… (no Up/restart/build)"
		}
	}
	for i, line := range wrap(status, pw-4) {
		if i >= 2 {
			break
		}
		c.put(px+2, py+ph-4+i, pw-4, line, warning)
	}
	if e.discard {
		c.hits = nil
		dw := min(80, pw-4)
		dx, dy := (c.w-dw)/2, c.h/2-4
		for y := dy; y < dy+8; y++ {
			c.put(dx, y, dw, "", slate)
		}
		c.box(dx, dy, dw, 8, "DISCARD UNSAVED TEXT?")
		question := "Discard unsaved editor text for " + e.project.Name + "?"
		if e.remote {
			question = "Discard REMOTE text · server " + e.server + "?"
			c.put(dx+2, dy+4, dw-4, safetext.OneLine(e.doc.Path), warning)
		}
		c.put(dx+2, dy+2, dw-4, question, warning)
		choice := "Cancel"
		if e.discardOK {
			choice = "OK"
		}
		c.put(dx+2, dy+3, dw-4, "Focused: "+choice, bright)
		if e.discardOK {
			c.focus = "discard-ok"
		} else {
			c.focus = "discard-cancel"
		}
		c.button(dx+2, dy+5, "OK", hitRegion{id: "discard-ok", token: m.modalID})
		c.button(dx+16, dy+5, "Cancel", hitRegion{id: "discard-cancel", token: m.modalID})
	}
}
