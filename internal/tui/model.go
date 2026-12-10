package tui

import (
	"context"
	"strings"
	"time"

	"dockdock/internal/docker"
	"dockdock/internal/safetext"

	tea "charm.land/bubbletea/v2"
)

const RefreshInterval = 3 * time.Second

type Backend interface {
	List(context.Context, docker.Section) ([]docker.Resource, error)
	Detail(context.Context, docker.Resource) (string, error)
	Logs(context.Context, docker.Resource) (string, error)
	Stats(context.Context, docker.Resource) (string, error)
	Mutate(context.Context, docker.Action) error
}

type refreshMsg struct {
	section    docker.Section
	generation uint64
	rows       []docker.Resource
	err        error
}

type tickMsg time.Time

type actionMsg struct {
	action docker.Action
	err    error
}

func (m *Model) ask(verb string) {
	if !m.allowAction("legacy:"+verb, m.current()) {
		return
	}
	if m.width < 36 || m.height < 10 {
		m.status = "Resize terminal before confirming actions"
		return
	}
	if m.busy {
		m.status = "Action already in progress"
		return
	}
	a, err := docker.NewAction(verb, m.current(), m.endpoint)
	if err != nil {
		m.status = err.Error()
		return
	}
	m.confirmOK = false
	m.filtering = false
	m.pending = &a
	m.modalID++
	m.status = ""
}

func (m *Model) confirmKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.pending = nil
		m.modalID++
		m.status = "Action cancelled"
	case "tab", "shift+tab", "left", "right", "up", "down":
		m.confirmOK = !m.confirmOK
	case "enter":
		if !m.confirmOK {
			m.pending = nil
			m.modalID++
			m.status = "Action cancelled"
			return nil
		}
		a := *m.pending
		if a.Endpoint != m.endpoint || !m.allowAction("legacy:"+a.Verb, a.Resource) {
			return nil
		}
		if m.width < 36 || m.height < 10 || len(m.confirmationLines()) > m.confirmCapacity() {
			m.status = "Resize terminal to show full confirmation"
			return nil
		}
		if !m.hasRenderedResource(a.Resource, a.Resource.Kind) {
			m.status = "Confirmed target changed/disappeared; cancel and select again"
			return nil
		}
		m.pending = nil
		m.modalID++
		m.busy = true
		m.status = "Working: " + a.Verb + " " + safetext.OneLine(a.Resource.Name)
		backend := m.backend
		ctx, cancel := context.WithCancel(m.ctx)
		m.opCancel = cancel
		return func() tea.Msg { return actionMsg{action: a, err: backend.Mutate(ctx, a)} }
	}
	return nil
}

type Model struct {
	backend          Backend
	ctx              context.Context
	cancel           context.CancelFunc
	banner, endpoint string
	section          docker.Section
	rows             [5][]docker.Resource
	selected         [5]string
	filter           [5]string
	filterCursor     [5]int
	loading          [5]bool
	refreshAfter     [5]bool
	listErrors       [5]string
	generation       [5]uint64
	filtering        bool
	status           string
	width, height    int
	pending          *docker.Action
	confirmOK        bool
	busy             bool
	pane             paneState
	hover            string
	modalID          uint64
	form             *operationForm
	formBackup       *operationForm
	menu             bool
	menuIndex        int
	pendingOp        *docker.Operation
	opGeneration     uint64
	opCancel         context.CancelFunc
	preparing        bool
	source           *composeEditor
	sourceGeneration uint64
}

func NewModel(ctx context.Context, b Backend, banner, endpoint string) *Model {
	ctx, cancel := context.WithCancel(ctx)
	return &Model{backend: b, ctx: ctx, cancel: cancel, banner: safetext.OneLine(banner), endpoint: endpoint, width: 80, height: 24}
}

func tick() tea.Cmd {
	return tea.Tick(RefreshInterval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Close cancels pending model work when the terminal program exits.
func (m *Model) Close() { m.cancel() }

func (m *Model) Init() tea.Cmd { return tea.Batch(m.refresh(m.section), tick()) }

func (m *Model) refresh(s docker.Section) tea.Cmd {
	if m.loading[s] {
		return nil
	}
	m.loading[s] = true
	m.generation[s]++
	generation := m.generation[s]
	backend, ctx := m.backend, m.ctx
	return func() tea.Msg {
		rows, err := backend.List(ctx, s)
		return refreshMsg{section: s, generation: generation, rows: rows, err: err}
	}
}

func (m *Model) visible() []docker.Resource {
	rows := []docker.Resource{}
	query := strings.ToLower(m.filter[m.section])
	for _, r := range m.rows[m.section] {
		if strings.Contains(strings.ToLower(safetext.OneLine(r.Name)+" "+safetext.OneLine(r.ID)+" "+safetext.OneLine(r.Summary)), query) {
			rows = append(rows, r)
		}
	}
	return rows
}

func (m *Model) index(rows []docker.Resource) int {
	for i, r := range rows {
		if r.Key == m.selected[m.section] {
			return i
		}
	}
	return 0
}

func (m *Model) current() docker.Resource {
	rows := m.visible()
	if len(rows) == 0 {
		return docker.Resource{}
	}
	return rows[m.index(rows)]
}

func (m *Model) move(delta int) {
	rows := m.visible()
	if len(rows) == 0 {
		return
	}
	i := min(max(m.index(rows)+delta, 0), len(rows)-1)
	m.selected[m.section] = rows[i].Key
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case sourceMsg:
		m.sourceResult(msg)
	case preparedMsg:
		if msg.generation != m.opGeneration {
			return m, nil
		}
		m.preparing = false
		if m.opCancel != nil {
			m.opCancel()
			m.opCancel = nil
		}
		m.busy = false
		if msg.err != nil {
			m.status = docker.CleanError(msg.err.Error())
			m.form = m.formBackup
			m.formBackup = nil
			if m.form != nil {
				m.form.error = m.status
			}
			m.modalID++
			return m, nil
		}
		m.formBackup = nil
		m.modalID++
		m.confirmOK = false
		m.pendingOp = &msg.operation
		m.status = "Review the captured operation"
		if msg.operation.ReadOnly {
			if msg.operation.Draft.Endpoint != m.endpoint || !m.allowAction(msg.operation.Draft.Kind, msg.operation.Draft.Resource) {
				m.pendingOp = nil
				return m, nil
			}
			m.pendingOp = nil
			m.busy = true
			return m, m.runOperation(msg.operation)
		}
	case operationMsg:
		if msg.generation != m.opGeneration {
			return m, nil
		}
		m.busy = false
		if m.opCancel != nil {
			m.opCancel()
			m.opCancel = nil
		}
		if msg.doc != nil && msg.err == nil {
			m.closePane()
			m.modalID++
			m.sourceGeneration++
			m.source = &composeEditor{project: msg.doc.Project, doc: msg.doc, text: msg.doc.Text}
			m.status = "Unsaved Create draft: Save creates reviewed directory/file; Cancel leaves nothing"
			return m, nil
		}
		m.status = "Completed " + msg.operation.Draft.Kind
		text := msg.output
		if msg.err != nil {
			text = docker.CleanError(msg.err.Error())
			m.status = text
		}
		m.closePane()
		m.pane.mode = "output"
		m.pane.title = msg.operation.Draft.Kind
		m.pane.content = safetext.Safe(text)
		if m.loading[m.section] {
			m.refreshAfter[m.section] = true
			return m, nil
		}
		return m, m.refresh(m.section)
	case handoffMsg:
		if msg.generation != m.opGeneration {
			return m, nil
		}
		if msg.err != nil {
			return m.Update(operationMsg{operation: msg.operation, generation: msg.generation, err: msg.err})
		}
		return m, tea.ExecProcess(msg.cmd, func(err error) tea.Msg {
			return operationMsg{operation: msg.operation, generation: msg.generation, output: "Interactive session ended", err: err}
		})
	case tea.PasteMsg:
		if m.source != nil {
			if !m.source.discard && m.source.focus == 0 {
				m.source.insert(msg.Content)
			}
		} else if m.form != nil {
			m.editForm(msg.Content)
		} else if m.pendingOp != nil || m.pending != nil {
			// Buttons-only confirmations deliberately ignore pasted text.
		} else if m.filtering {
			m.editSearch("", msg.Content)
		}
	case clickMsg:
		return m, m.mouseClick(msg.hit)
	case hoverMsg:
		m.hover = string(msg)
	case wheelMsg:
		if m.source != nil {
			if m.source.preview && !m.source.discard {
				m.source.offset = max(0, m.source.offset+msg.delta)
			}
			return m, nil
		}
		if m.pending == nil && m.pendingOp == nil && m.form == nil && !m.menu {
			if msg.pane {
				m.pane.offset = min(max(0, m.pane.offset+msg.delta), max(0, len(m.paneLines())-m.paneCapacity()))
			} else {
				m.move(msg.delta)
			}
		}
	case tea.WindowSizeMsg:
		m.modalID++
		m.width = max(1, msg.Width)
		m.height = max(1, msg.Height)
		m.pane.offset = min(m.pane.offset, max(0, len(m.paneLines())-m.paneCapacity()))
	case paneMsg:
		if msg.generation != m.pane.generation || m.pane.mode == "" {
			return m, nil
		}
		m.pane.loading = false
		m.pane.content = safetext.Safe(msg.content)
		if msg.err != nil {
			m.pane.content = docker.CleanError(msg.err.Error())
			m.status = m.pane.content
		}
		m.pane.offset = min(m.pane.offset, max(0, len(m.paneLines())-m.paneCapacity()))
	case refreshMsg:
		if msg.generation != m.generation[msg.section] {
			return m, nil
		}
		m.loading[msg.section] = false
		if m.refreshAfter[msg.section] {
			m.refreshAfter[msg.section] = false
			return m, m.refresh(msg.section)
		}
		if msg.err != nil {
			m.listErrors[msg.section] = docker.CleanError(msg.err.Error())
			return m, nil
		}
		m.listErrors[msg.section] = ""
		m.rows[msg.section] = msg.rows
		found := false
		for _, r := range msg.rows {
			if r.Key == m.selected[msg.section] {
				found = true
				break
			}
		}
		if !found {
			m.selected[msg.section] = ""
			if len(msg.rows) > 0 {
				m.selected[msg.section] = msg.rows[0].Key
			}
		}
	case tickMsg:
		if m.source != nil || m.pending != nil || m.pendingOp != nil || m.form != nil || m.menu || m.busy {
			return m, tick()
		}
		return m, tea.Batch(m.refresh(m.section), tick())
	case actionMsg:
		if m.opCancel != nil {
			m.opCancel()
			m.opCancel = nil
		}
		m.busy = false
		m.status = "Completed: " + msg.action.Verb + " " + safetext.OneLine(msg.action.Resource.Name)
		if msg.err != nil {
			m.status = docker.CleanError(msg.err.Error())
		}
		// A queued refresh runs after an old in-flight list completes, so the
		// post-action list cannot overlap it or apply a pre-action snapshot.
		s := msg.action.Resource.Kind
		if m.loading[s] {
			m.refreshAfter[s] = true
			return m, nil
		}
		return m, m.refresh(s)
	case tea.KeyPressMsg:
		k := msg.String()
		if m.source != nil {
			if k == "ctrl+c" {
				m.requestSourceClose()
				return m, nil
			}
			return m, m.sourceKey(k, msg.Text)
		}
		if k == "ctrl+c" {
			m.cancel()
			return m, tea.Quit
		}
		if m.form != nil {
			return m, m.formKey(k, msg.Text)
		}
		if m.pendingOp != nil {
			switch k {
			case "esc":
				m.pendingOp = nil
				m.modalID++
			case "tab", "shift+tab", "left", "right", "up", "down":
				m.confirmOK = !m.confirmOK
			case "enter":
				if !m.confirmOK {
					m.pendingOp = nil
					m.modalID++
					return m, nil
				}
				return m, m.submitOperation(true)
			}
			return m, nil
		}
		if m.menu {
			items := specs(m.section)
			switch k {
			case "esc":
				m.menu = false
				m.modalID++
			case "j", "down", "tab":
				m.menuIndex = min(len(items)-1, m.menuIndex+1)
			case "k", "up", "shift+tab":
				m.menuIndex = max(0, m.menuIndex-1)
			case "enter":
				if len(items) > 0 {
					return m, m.openOperation(items[m.menuIndex], m.current())
				}
			}
			return m, nil
		}
		if m.pending != nil {
			return m, m.confirmKey(msg)
		}
		if m.filtering {
			switch k {
			case "esc":
				m.filtering = false
				m.filter[m.section] = ""
				m.filterCursor[m.section] = 0
			case "enter", "tab", "shift+tab":
				m.filtering = false
			default:
				m.editSearch(k, msg.Text)
			}
			return m, nil
		}
		if m.busy && k == "enter" {
			return m, nil
		}
		if m.pane.mode != "" && k != "q" {
			return m, m.paneKey(k)
		}
		for _, b := range actionBindings(m.section) {
			if k == b.key || (k == "delete" && b.key == "d") {
				for _, spec := range specs(m.section) {
					if spec.kind == b.kind {
						return m, m.openOperation(spec, m.current())
					}
				}
			}
		}
		switch k {
		case "g":
			return m, m.openPane("disk")
		case "e":
			return m, m.openSource()
		case "a":
			m.closePane()
			m.menu = true
			m.menuIndex = 0
			m.modalID++
		case "n":
			for _, spec := range specs(m.section) {
				if !spec.target {
					return m, m.openOperation(spec, docker.Resource{})
				}
			}
		case "esc":
			if m.busy {
				m.cancelJob()
			}
		case "enter":
			return m, m.openPane("detail")
		case "l":
			return m, m.openPane("logs")
		case "t":
			return m, m.openPane("stats")
		case "?":
			return m, m.openPane("help")
		case "q":
			m.cancel()
			return m, tea.Quit
		case "j", "down":
			m.move(1)
		case "k", "up":
			m.move(-1)
		case "1", "2", "3", "4", "5":
			m.modalID++
			m.section = visualSections[int(k[0]-'1')]
			return m, m.refresh(m.section)
		case "shift+tab":
			m.modalID++
			m.section = adjacentSection(m.section, -1)
			return m, m.refresh(m.section)
		case "tab":
			m.modalID++
			m.section = adjacentSection(m.section, 1)
			return m, m.refresh(m.section)
		case "/":
			m.filtering = true
			m.filterCursor[m.section] = len([]rune(m.filter[m.section]))
		case "r":
			return m, m.refresh(m.section)
		case "s":
			m.ask("start")
		case "S":
			m.ask("stop")
		case "R":
			m.ask("restart")
		case "d", "delete":
			m.ask("remove")
		}
	}
	return m, nil
}
