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

type progressiveLister interface {
	ListBase(context.Context, docker.Section) ([]docker.Resource, error)
	EnrichList(context.Context, docker.Section, []docker.Resource) ([]docker.Resource, error)
}

type enrichMsg struct {
	endpoint   string
	section    docker.Section
	generation uint64
	base, rows []docker.Resource
	err        error
}

type refreshMsg struct {
	endpoint    string
	progressive bool
	section     docker.Section
	generation  uint64
	rows        []docker.Resource
	err         error
}

type tickMsg struct {
	endpoint   string
	generation uint64
}

// holdMsg publishes held first-load base rows after the publication hold
// expires before metadata completion.
type holdMsg struct {
	endpoint   string
	section    docker.Section
	generation uint64
	base       []docker.Resource
}

type actionMsg struct {
	generation uint64
	action     docker.Action
	err        error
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
		m.opGeneration++
		generation := m.opGeneration
		ctx, cancel := context.WithCancel(m.ctx)
		m.opCancel = cancel
		return func() tea.Msg { return actionMsg{generation: generation, action: a, err: backend.Mutate(ctx, a)} }
	}
	return nil
}

type Model struct {
	metrics              hostMetricsState
	listGate             chan struct{}
	closed               bool
	sessionCtx           context.Context
	endpointCancel       context.CancelFunc
	connections          *connectionsState
	connectionGeneration uint64
	connectionCancel     context.CancelFunc
	backend              Backend
	ctx                  context.Context
	cancel               context.CancelFunc
	banner, endpoint     string
	transport            string
	section              docker.Section
	rows                 [5][]docker.Resource
	selected             [5]string
	filter               [5]string
	filterCursor         [5]int
	loading              [5]bool
	enriching            [5]bool
	listCancel           [5]context.CancelFunc
	loaded               [5]bool
	completedAt          [5]time.Time
	loadFailures         [5]uint8
	pollGeneration       uint64
	pollPending          uint64
	pollCancel           context.CancelFunc
	refreshInterval      time.Duration
	refreshConfigured    bool
	refreshAfter         [5]bool
	manualRead           [5]bool
	pendingBase          [5][]docker.Resource
	rowMeta              [5]metaDisplay
	enrichWait           [5]chan tea.Msg
	publishHold          time.Duration
	listErrors           [5]string
	generation           [5]uint64
	filtering            bool
	status               string
	width, height        int
	pending              *docker.Action
	confirmOK            bool
	busy                 bool
	pane                 paneState
	hover                string
	modalID              uint64
	form                 *operationForm
	formBackup           *operationForm
	menu                 bool
	menuIndex            int
	pendingOp            *docker.Operation
	opGeneration         uint64
	opCancel             context.CancelFunc
	preparing            bool
	source               *composeEditor
	sourceGeneration     uint64
	memoryGeneration     uint64
	memoryCancel         context.CancelFunc
	memoryGate           chan struct{}
	startup              *startupState
	startupGeneration    uint64
	startupCancel        context.CancelFunc
	remote               *remoteComposeState
	remoteGeneration     uint64
	remoteCancel         context.CancelFunc
	remotePending        map[uint64]string // captured endpoint for completions after cancellation
}

func NewModel(ctx context.Context, b Backend, banner, endpoint string) *Model {
	ctx, cancel := context.WithCancel(ctx)
	endpointCtx, endpointCancel := context.WithCancel(ctx)
	m := &Model{listGate: make(chan struct{}, 2), backend: b, ctx: endpointCtx, sessionCtx: ctx, endpointCancel: endpointCancel, cancel: cancel, banner: safetext.OneLine(banner), endpoint: endpoint, width: 80, height: 24, publishHold: 250 * time.Millisecond}
	if provider, ok := b.(connectionProvider); ok {
		m.transport = safetext.OneLine(provider.ActiveConnection().Kind)
	}
	return m
}

// Close cancels pending model work when the terminal program exits.
func (m *Model) Close() {
	if m.closed {
		return
	}
	m.closed = true
	m.resetHostMetrics()
	m.cancel()
	if closer, ok := m.backend.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	m.closeStartup()
	m.closeConnections()
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.refresh(m.section), m.lastServerProbe(), m.sampleHostMetrics())
}

func (m *Model) refresh(s docker.Section) tea.Cmd {
	if m.loading[s] {
		return nil
	}
	if m.pollCancel != nil {
		m.pollCancel()
	}
	m.loading[s] = true
	m.enriching[s] = false
	m.generation[s]++
	generation := m.generation[s]
	if m.listCancel[s] != nil {
		m.listCancel[s]()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.listCancel[s] = cancel
	backend, endpoint, gate := m.backend, m.endpoint, m.listGate
	return func() tea.Msg {
		if err := acquireListSlot(ctx, gate); err != nil {
			return refreshMsg{endpoint: endpoint, section: s, generation: generation, err: err}
		}
		defer func() { <-gate }()
		if p, ok := backend.(progressiveLister); ok && (s == docker.Containers || s == docker.Images) {
			rows, err := p.ListBase(ctx, s)
			return refreshMsg{endpoint: endpoint, progressive: true, section: s, generation: generation, rows: rows, err: err}
		}
		rows, err := backend.List(ctx, s)
		return refreshMsg{endpoint: endpoint, section: s, generation: generation, rows: rows, err: err}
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

// publishRows installs a new row snapshot for s together with how its unknown
// metadata should render, and repairs the selection around the new identities.
func (m *Model) publishRows(s docker.Section, rows []docker.Resource, meta metaDisplay) {
	m.rows[s] = rows
	m.loaded[s] = true
	m.rowMeta[s] = meta
	found := false
	for _, r := range rows {
		if r.Key == m.selected[s] {
			found = true
			break
		}
	}
	if !found {
		m.selected[s] = ""
		if len(rows) > 0 {
			m.selected[s] = rows[0].Key
		}
	}
}

// samePending reports whether base still matches the in-flight progressive
// request and the rows it may be published against. Late results can never
// retarget resources whose full identity changed.
func (m *Model) samePending(s docker.Section, base []docker.Resource) bool {
	if !sameListIdentity(base, m.pendingBase[s]) {
		return false
	}
	return len(m.rows[s]) == 0 || sameListIdentity(base, m.rows[s])
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.closed {
		return m, nil
	}
	switch msg := msg.(type) {
	case connectionMemoryMsg:
		m.connectionMemoryResult(msg)
	case startupMsg:
		return m, m.startupProbeResult(msg)
	case remoteComposeMsg:
		return m, m.remoteComposeResult(msg)
	case connectionResultMsg:
		return m, m.connectionResult(msg)
	case connectionsMsg:
		m.connectionsResult(msg)
	case sourceMsg:
		return m, m.sourceResult(msg)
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
		return m, m.postActionRefresh(m.section)
	case handoffMsg:
		if msg.generation != m.opGeneration {
			return m, nil
		}
		if msg.err != nil {
			return m.Update(operationMsg{operation: msg.operation, generation: msg.generation, err: msg.err})
		}
		callback := func(err error) tea.Msg {
			return operationMsg{operation: msg.operation, generation: msg.generation, output: "Interactive session ended", err: err}
		}
		if msg.bridge != nil {
			return m, tea.Exec(msg.bridge, callback)
		}
		return m, tea.ExecProcess(msg.cmd, callback)
	case tea.PasteMsg:
		if m.connections != nil {
			m.connectionEdit("", msg.Content)
			return m, nil
		}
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
		if msg.token != m.modalID || msg.owner != m.wheelOwner() {
			return m, nil
		}
		if m.startup != nil {
			return m, nil
		}
		if m.remote != nil {
			return m, nil
		}
		if m.connections != nil {
			m.moveConnection(msg.delta)
			return m, nil
		}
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
	case holdMsg:
		if msg.endpoint != m.endpoint || msg.generation != m.generation[msg.section] || !m.samePending(msg.section, msg.base) {
			return m, nil
		}
		wait := m.enrichWait[msg.section]
		m.enrichWait[msg.section] = nil
		if !m.loaded[msg.section] {
			// The hold expired before metadata: show the verified base rows
			// with a quiet pending subline until enrichment lands.
			m.publishRows(msg.section, msg.base, metaPending)
		}
		if wait == nil {
			return m, nil
		}
		return m, func() tea.Msg { return <-wait }
	case enrichMsg:
		if msg.endpoint != m.endpoint || msg.section != m.section || msg.generation != m.generation[msg.section] || !m.samePending(msg.section, msg.base) {
			return m, nil
		}
		m.loading[msg.section] = false
		m.enriching[msg.section] = false
		m.pendingBase[msg.section] = nil
		m.enrichWait[msg.section] = nil
		if m.refreshAfter[msg.section] {
			m.refreshAfter[msg.section] = false
			m.invalidateReads()
			return m, m.refresh(msg.section)
		}
		if msg.err != nil {
			// Never present pre-error metadata as current: fall back to base
			// rows whose unknown fields render as quiet placeholders.
			m.listErrors[msg.section] = docker.CleanError(msg.err.Error())
			m.publishRows(msg.section, msg.base, metaFailed)
		} else if sameListIdentity(msg.base, msg.rows) {
			m.listErrors[msg.section] = ""
			m.publishRows(msg.section, msg.rows, metaCurrent)
		} else {
			// Enriched identities drifted from the request base and can never
			// be shown against changed resources.
			m.publishRows(msg.section, msg.base, metaFailed)
		}
		m.completeRefresh(msg.section, msg.err)
		m.finishRead(msg.section)
		return m, m.poll()
	case refreshMsg:
		if msg.endpoint != m.endpoint || msg.generation != m.generation[msg.section] {
			return m, nil
		}
		m.loading[msg.section] = false
		if m.refreshAfter[msg.section] {
			m.refreshAfter[msg.section] = false
			m.invalidateReads()
			return m, m.refresh(msg.section)
		}
		if msg.err != nil {
			m.listErrors[msg.section] = docker.CleanError(msg.err.Error())
			m.completeRefresh(msg.section, msg.err)
			m.finishRead(msg.section)
			return m, m.poll()
		}
		m.listErrors[msg.section] = ""
		if msg.progressive && len(msg.rows) > 0 {
			base := append([]docker.Resource(nil), msg.rows...)
			// Each holder keeps its own snapshot so late publications can be
			// identity-checked against independently mutated state.
			m.pendingBase[msg.section] = append([]docker.Resource(nil), base...)
			p := m.backend.(progressiveLister)
			ctx, cancel := context.WithCancel(m.ctx)
			if m.listCancel[msg.section] != nil {
				m.listCancel[msg.section]()
			}
			m.listCancel[msg.section] = cancel
			endpoint, section, generation := msg.endpoint, msg.section, msg.generation
			gate := m.listGate
			m.loading[msg.section] = true
			m.enriching[msg.section] = true
			m.completedAt[msg.section] = time.Now()
			enrich := func() tea.Msg {
				result := append([]docker.Resource(nil), base...)
				if err := acquireListSlot(ctx, gate); err != nil {
					return enrichMsg{endpoint: endpoint, section: section, generation: generation, base: result, err: err}
				}
				defer func() { <-gate }()
				rows, err := p.EnrichList(ctx, section, append([]docker.Resource(nil), result...))
				return enrichMsg{endpoint: endpoint, section: section, generation: generation, base: result, rows: rows, err: err}
			}
			if !m.loaded[msg.section] {
				// First load: hold base publication briefly so a fast metadata
				// pass publishes its rows atomically; slow metadata falls back
				// to the held base rows with a quiet pending subline.
				wait := make(chan tea.Msg, 1)
				m.enrichWait[msg.section] = wait
				hold := m.publishHold
				return m, func() tea.Msg {
					go func() { wait <- enrich() }()
					timer := time.NewTimer(hold)
					defer timer.Stop()
					select {
					case msg := <-wait:
						return msg
					case <-timer.C:
						return holdMsg{endpoint: endpoint, section: section, generation: generation, base: append([]docker.Resource(nil), base...)}
					case <-ctx.Done():
						return <-wait
					}
				}
			}
			if !sameListIdentity(base, m.rows[msg.section]) {
				// Changed identity set: publish the new base rows early.
				// With a matching identity the displayed rows keep showing
				// until enrichment completes, so values never degrade.
				m.publishRows(msg.section, base, metaPending)
			}
			return m, enrich
		}
		m.publishRows(msg.section, msg.rows, metaCurrent)
		m.completeRefresh(msg.section, nil)
		m.finishRead(msg.section)
		return m, m.poll()
	case hostMetricsMsg:
		return m, m.completeHostMetrics(msg)
	case hostMetricsTickMsg:
		if msg.endpoint != m.endpoint || msg.generation != m.metrics.generation || !m.metrics.waiting || m.closed {
			return m, nil
		}
		m.metrics.waiting = false
		return m, m.sampleHostMetrics()
	case tickMsg:
		if msg.generation != m.pollPending {
			return m, nil
		}
		m.pollPending = 0
		m.pollCancel = nil
		if !m.pollingEnabled() {
			return m, nil
		}
		if msg.endpoint != m.endpoint || msg.generation != m.pollGeneration {
			if m.loading[m.section] {
				return m, nil
			}
			return m, m.poll()
		}
		if m.loading[m.section] {
			return m, nil
		}
		if m.pane.mode != "" || m.startup != nil || m.remote != nil || m.connections != nil || m.source != nil || m.pending != nil || m.pendingOp != nil || m.form != nil || m.menu || m.busy {
			return m, m.poll()
		}
		if time.Since(m.completedAt[m.section]) < m.retryDelay(m.section) {
			return m, m.poll()
		}
		return m, m.refresh(m.section)
	case actionMsg:
		if msg.generation != m.opGeneration || msg.action.Endpoint != m.endpoint {
			return m, nil
		}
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
		return m, m.postActionRefresh(s)
	case tea.KeyPressMsg:
		k := msg.String()
		if m.connections != nil {
			if m.connections.mode != "" {
				return m, m.connectionFormKey(k, msg.Text)
			}
			return m, m.connectionsKey(k)
		}
		if m.startup != nil {
			return m, m.startupKey(k)
		}
		if m.remote != nil {
			return m, m.remoteComposeKey(k)
		}
		if k == "f2" {
			return m, m.openConnections()
		}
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
			return m, m.visitSection(visualSections[int(k[0]-'1')])
		case "shift+tab":
			return m, m.visitSection(adjacentSection(m.section, -1))
		case "tab":
			return m, m.visitSection(adjacentSection(m.section, 1))
		case "/":
			m.filtering = true
			m.filterCursor[m.section] = len([]rune(m.filter[m.section]))
		case "r":
			return m, m.manualRefresh(m.section)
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
