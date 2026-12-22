package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

type connectionBackend struct {
	fakeBackend
	connections []docker.Connection
	active      docker.Connection
	next        docker.Docker
	calls       []string
	request     context.Context
	err         error
	input       docker.SSHConnection
	captured    docker.Connection
	last        docker.LastConnection
	lastOK      bool
	remembered  []docker.Connection
	forgot      int
}

func (b *connectionBackend) Connections(ctx context.Context) ([]docker.Connection, error) {
	b.calls = append(b.calls, "list")
	b.request = ctx
	return b.connections, b.err
}
func (b *connectionBackend) ActiveConnection() docker.Connection { return b.active }
func (b *connectionBackend) LastConnection() (docker.LastConnection, bool) {
	b.calls = append(b.calls, "last")
	return b.last, b.lastOK
}
func (b *connectionBackend) RememberConnection(ctx context.Context, c docker.Connection) error {
	b.calls = append(b.calls, "remember")
	b.remembered = append(b.remembered, c)
	return nil
}
func (b *connectionBackend) ForgetLastConnection(ctx context.Context) error {
	b.calls = append(b.calls, "forget")
	b.forgot++
	return nil
}
func (b *connectionBackend) Connect(ctx context.Context, c docker.Connection) (docker.Docker, error) {
	b.calls = append(b.calls, "connect")
	b.request = ctx
	b.captured = c
	return b.next, b.err
}
func (b *connectionBackend) CreateConnection(ctx context.Context, in docker.SSHConnection) (docker.Connection, error) {
	b.calls = append(b.calls, "create")
	b.request = ctx
	b.input = in
	return docker.Connection{Name: in.Name, Identity: "created", Kind: "SSH"}, b.err
}
func (b *connectionBackend) UpdateConnection(ctx context.Context, c docker.Connection, in docker.SSHConnection) (docker.Connection, error) {
	b.calls = append(b.calls, "update")
	b.request = ctx
	b.captured = c
	b.input = in
	if b.err != nil {
		return docker.Connection{}, b.err
	}
	address, err := docker.ValidateSSHConnection(in)
	if err != nil {
		return docker.Connection{}, err
	}
	updated := docker.Connection{Name: c.Name, Kind: "SSH", Address: address, Identity: c.Identity + "-edited"}
	for i := range b.connections {
		if b.connections[i].Name == c.Name {
			b.connections[i] = updated
		}
	}
	return updated, nil
}
func (b *connectionBackend) RemoveConnection(ctx context.Context, c docker.Connection) error {
	b.calls = append(b.calls, "remove")
	b.request = ctx
	b.captured = c
	return b.err
}
func connectionFixture() *connectionBackend {
	return &connectionBackend{active: docker.Connection{Name: "local", Kind: "Local", Identity: "old"}, connections: []docker.Connection{{Name: "demo", Kind: "SSH", Address: "ssh://demo.example", Identity: "demo-id"}, {Name: "spare", Kind: "Local", Address: "unix:///demo", Identity: "spare-id"}}}
}
func TestConnectionsListVertical(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	for _, size := range [][2]int{{76, 22}, {80, 24}, {76, 25}, {144, 42}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		cmd := physical(m, tea.KeyF2, 0)
		if cmd == nil {
			t.Fatal("F2 must schedule Connections")
		}
		if len(b.calls) != 0 {
			t.Fatal("synchronous provider IO")
		}
		m.Update(cmd())
		text := ansi.Strip(m.View().Content)
		for _, s := range []string{"CONNECTIONS", "demo", "Test", "Connect", "Add SSH", "Remove", "Refresh", "Close", "Local"} {
			if !strings.Contains(text, s) {
				t.Fatalf("missing %s: %s", s, text)
			}
		}
		for _, line := range strings.Split(text, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("width overflow")
			}
		}
		old := renderedClick(t, m.View(), "[ Refresh ]")
		m.Update(renderedClick(t, m.View(), "[ Close ]")())
		m.Update(old())
		if len(b.calls) != 1 {
			t.Fatal("stale click triggered IO")
		}
		b.calls = nil
	}
}
func TestConnectionsUnavailable(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "local", "old")
	if physical(m, tea.KeyF2, 0) != nil {
		t.Fatal("unexpected request")
	}
	if !strings.Contains(m.status, "unavailable") {
		t.Fatal("missing unavailable status")
	}
}
func TestConnectionsTestAndConnectIsolation(t *testing.T) {
	b := connectionFixture()
	b.next = docker.Docker{Endpoint: docker.Endpoint{Host: "ssh://demo.example"}}
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	oldctx := m.ctx
	m.confirmOK = true
	for i := range m.rows {
		m.rows[i] = fixtureRows()
		m.filter[i] = "query"
		m.selected[i] = "old"
		m.filterCursor[i] = 5
		m.listErrors[i] = "error"
		m.refreshAfter[i] = true
		m.loaded[i] = true
		m.completedAt[i] = time.Now()
		m.enriching[i] = true
		m.generation[i] = 4
	}
	m.Update(renderedClick(t, m.View(), "[ Test ]")())
	if len(b.calls) != 0 {
		t.Fatal("synchronous test")
	}
	// Obtain a fresh command through keyboard after cancel/reopen.
	key(m, "esc")
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	_, cmd := m.Update(renderedClick(t, m.View(), "[ Test ]")())
	if cmd == nil {
		t.Fatal("missing async Test")
	}
	m.Update(cmd())
	if m.endpoint != "old" || oldctx.Err() != nil || m.backend != b {
		t.Fatal("Test switched endpoint")
	}
	_, cmd = m.Update(renderedClick(t, m.View(), "[ Connect ]")())
	if cmd == nil {
		t.Fatal("missing async Connect")
	}
	_, refresh := m.Update(cmd())
	if refresh == nil || m.endpoint != b.next.ActiveConnection().Identity || m.ctx.Err() != nil || !errors.Is(oldctx.Err(), context.Canceled) {
		t.Fatal("context switch lifecycle")
	}
	for i := range m.rows {
		if len(m.rows[i]) != 0 || m.filter[i] != "" || m.selected[i] != "" || m.filterCursor[i] != 0 || m.listErrors[i] != "" || m.refreshAfter[i] || m.loaded[i] || !m.completedAt[i].IsZero() || m.enriching[i] || m.generation[i] <= 4 {
			t.Fatal("cache survived switch", i)
		}
	}
	if m.connections != nil || m.confirmOK {
		t.Fatal("Connect did not close/reset modal")
	}
}
func TestConnectionsBusyAndSourceGuards(t *testing.T) {
	for _, state := range []string{"busy", "preparing", "pending", "pendingOp", "form", "menu", "backup"} {
		t.Run(state, func(t *testing.T) {
			m := NewModel(context.Background(), connectionFixture(), "local", "old")
			switch state {
			case "busy":
				m.busy = true
			case "preparing":
				m.preparing = true
			case "pending":
				m.pending = &docker.Action{}
			case "pendingOp":
				m.pendingOp = &docker.Operation{}
			case "form":
				m.form = &operationForm{}
			case "menu":
				m.menu = true
			case "backup":
				m.formBackup = &operationForm{}
			}
			if physical(m, tea.KeyF2, 0) != nil || m.connections != nil {
				t.Fatal("busy state opened modal", state)
			}
		})
	}
	m := NewModel(context.Background(), connectionFixture(), "local", "old")
	m.source = &composeEditor{doc: &docker.ComposeDocument{Text: "original"}, text: "changed"}
	physical(m, tea.KeyF2, 0)
	if m.connections != nil || !m.source.discard || m.source.discardOK || m.source.text != "changed" {
		t.Fatal("dirty source not protected")
	}
	key(m, "enter")
	if m.source == nil || m.source.discard {
		t.Fatal("Cancel must retain editor")
	}
	m.source.text = "original"
	physical(m, tea.KeyF2, 0)
	if m.connections != nil || m.source == nil {
		t.Fatal("clean source must close explicitly")
	}
}
func TestConnectionsStaleLegacyActionCannotCancelNewWork(t *testing.T) {
	m := NewModel(context.Background(), connectionFixture(), "local", "new-endpoint")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.opCancel = cancel
	m.busy = true
	m.status = "new work"
	a, _ := docker.NewAction("start", fixtureRows()[0], "old-endpoint")
	_, cmd := m.Update(actionMsg{action: a})
	if cmd != nil || ctx.Err() != nil || !m.busy || m.status != "new work" {
		t.Fatal("stale legacy action mutated new work")
	}
}
func TestConnectionsAddSSHReviewVertical(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	m.Update(renderedClick(t, m.View(), "[ Add SSH ]")())
	text := ansi.Strip(m.View().Content)
	for _, s := range []string{"Name", "Host", "User", "Port", "Review", "Cancel"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing field/control", s, text)
		}
	}
	key(m, "demo-new")
	key(m, "tab")
	key(m, "demo.example")
	key(m, "tab")
	key(m, "operator")
	key(m, "tab")
	key(m, "2222")
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	if len(b.calls) != 0 {
		t.Fatal("review created context")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "ssh://operator@demo.example:2222") {
		t.Fatal("missing review URL")
	}
	key(m, "enter")
	if len(b.calls) != 0 {
		t.Fatal("default Enter created context")
	}
	m.Update(renderedClick(t, m.View(), "[ Review ]")())
	key(m, "tab")
	cmd := key(m, "enter")
	if cmd == nil || len(b.calls) != 0 {
		t.Fatal("create not asynchronous")
	}
	m.Update(cmd())
	if b.input != (docker.SSHConnection{Name: "demo-new", Host: "demo.example", User: "operator", Port: "2222"}) {
		t.Fatal("wrong metadata", b.input)
	}
	if m.endpoint != "old" {
		t.Fatal("create switched endpoint")
	}
}
func TestConnectionsRemoveReviewVertical(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	m.Update(renderedClick(t, m.View(), "[ Remove ]")())
	text := ansi.Strip(m.View().Content)
	for _, s := range []string{"Docker CLI", "metadata", "server resources", "SSH keys", "known_hosts", "demo"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing scope", s, text)
		}
	}
	key(m, "enter")
	if len(b.calls) != 0 {
		t.Fatal("default Enter removed")
	}
	m.Update(renderedClick(t, m.View(), "[ Remove ]")())
	key(m, "tab")
	cmd := key(m, "enter")
	if cmd == nil || len(b.calls) != 0 {
		t.Fatal("remove not async")
	}
	m.Update(cmd())
	if b.captured.Identity != "demo-id" || m.endpoint != "old" {
		t.Fatal("wrong target or endpoint")
	}
}
func TestConnectionsRemovalGuardsAndFit(t *testing.T) {
	for _, target := range []docker.Connection{{Name: "default", Identity: "d"}, {Name: "local", Identity: "different"}, {Name: "alias", Identity: "old"}, {Name: "cli", Identity: "cli", Current: true}} {
		b := connectionFixture()
		b.connections = []docker.Connection{target}
		m := NewModel(context.Background(), b, "local", "old")
		m.Update(physical(m, tea.KeyF2, 0)())
		b.calls = nil
		m.Update(renderedClick(t, m.View(), "[ Remove ]")())
		if m.connections.mode == "remove" || !strings.Contains(m.connections.err, "cannot be removed") {
			t.Fatal("protected removal review opened", target)
		}
		if m.connectionsClick(hitRegion{id: "connection-ok", token: m.modalID}) != nil || len(b.calls) != 0 {
			t.Fatal("protected context removal", target)
		}
	}
	b := connectionFixture()
	b.connections[0].Address = "ssh://" + strings.Repeat("long-host", 200)
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.Update(renderedClick(t, m.View(), "[ Remove ]")())
	key(m, "tab")
	if key(m, "enter") != nil {
		t.Fatal("clipped confirmation accepted")
	}
}
func TestConnectionsKeyboardWheelPasteAndNarrowGuard(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	b.calls = nil
	key(m, "tab")
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("keyboard Test unreachable")
	}
	m.Update(cmd())
	key(m, "tab")
	key(m, "tab")
	key(m, "enter")
	if m.connections.mode != "add" {
		t.Fatal("keyboard Add unreachable")
	}
	m.Update(tea.PasteMsg{Content: "de界mo"})
	physical(m, tea.KeyHome, 0)
	key(m, "x")
	physical(m, tea.KeyDelete, 0)
	if m.connections.values[0] != "xe界mo" {
		t.Fatal("caret editing broken", m.connections.values)
	}
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	m.Update(tea.PasteMsg{Content: "bad"})
	key(m, "z")
	if m.connections.values[0] != "xe界mo" {
		t.Fatal("hidden input accepted")
	}
	key(m, "esc")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	before := m.selected
	m.Update(wheelMsg{token: m.modalID, owner: m.wheelOwner(), delta: 1})
	if m.selected != before {
		t.Fatal("wheel leaked to dashboard")
	}
}

type connectionCreateBackend struct {
	fakeOperations
	created int
}

func (b *connectionCreateBackend) CreateComposeDraft(context.Context, docker.Operation) (*docker.ComposeDocument, error) {
	b.created++
	return &docker.ComposeDocument{}, nil
}
func TestConnectionsComposeCreateCapturesBackend(t *testing.T) {
	b := &connectionCreateBackend{}
	m := NewModel(context.Background(), b, "local", "old")
	cmd := m.runOperation(docker.Operation{Draft: docker.Draft{Kind: "compose.create"}})
	m.backend = &fakeOperations{}
	msg := cmd().(operationMsg)
	if msg.err != nil || b.created != 1 {
		t.Fatal("Compose create reread mutable model backend", msg.err)
	}
}
func TestConnectionsWheelStalenessAndSelectionIdentity(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	v := m.View()
	wheel := v.OnMouse(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if wheel == nil {
		t.Fatal("wheel missing")
	}
	key(m, "down")
	if m.connections.selected != 1 {
		t.Fatal("selection did not move")
	}
	key(m, "home")
	m.Update(wheel())
	if m.connections.selected != 0 {
		t.Fatal("stale wheel changed selection")
	}
	old := renderedClick(t, m.View(), "[ Connect ]")
	key(m, "down")
	if _, cmd := m.Update(old()); cmd != nil {
		t.Fatal("old target hit accepted")
	}
	key(m, "home")
	if m.connections.selected != 0 {
		t.Fatal("home did not select first")
	}
}
func TestConnectionsSidebarAndDiscoverability(t *testing.T) {
	for _, height := range []int{22, 24, 25, 42} {
		m := NewModel(context.Background(), connectionFixture(), "local", "old")
		m.height = height
		m.rows[docker.Networks] = fixtureRows()
		v := m.View()
		_, cmd := m.Update(renderedClick(t, v, "[ Connections ]")())
		if cmd == nil {
			t.Fatal("sidebar did not schedule list")
		}
	}
	m := NewModel(context.Background(), connectionFixture(), "local", "old")
	if !strings.Contains(m.helpText(), "F2") || !strings.Contains(actionBar(docker.Networks), "F2 Connections") {
		t.Fatal("missing discoverability")
	}
}
func TestConnectionsPolicyRenderingAndExpiredRequests(t *testing.T) {
	b := connectionFixture()
	b.connections[0].Disabled = "Unsupported transport"
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	if !strings.Contains(ansi.Strip(m.View().Content), "Unsupported transport") {
		t.Fatal("disabled reason hidden")
	}
	if m.connectionRequest("test") != nil {
		t.Fatal("disabled Test allowed")
	}
	b.connections[0].Disabled = ""
	m.Update(m.listConnections()())
	_, cmd := m.Update(renderedClick(t, m.View(), "[ Test ]")())
	if cmd == nil {
		t.Fatal("test request missing")
	}
	m.connectionCancel()
	m.Update(cmd())
	if !strings.Contains(ansi.Strip(m.View().Content), "canceled") {
		t.Fatal("canceled provider success accepted")
	}
	if _, cmd := m.Update(tickMsg{endpoint: m.endpoint, generation: m.pollGeneration}); cmd == nil {
		t.Fatal("tick rescheduling missing")
	}
	if b.lists != 0 {
		t.Fatal("connection modal refreshed dashboard")
	}
}
func TestConnectionsAddValidationAndStaleApproval(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.startConnectionAdd()
	m.connections.values = [4]string{"demo", "host", "operator", "022"}
	m.reviewConnectionAdd()
	if m.connections.mode != "add" || m.connections.err == "" {
		t.Fatal("invalid port reviewed")
	}
	m.connections.values[3] = "22"
	m.reviewConnectionAdd()
	ok := renderedClick(t, m.View(), "[ OK ]")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	if _, cmd := m.Update(ok()); cmd != nil {
		t.Fatal("pre-resize approval accepted")
	}
	m.connections.values = [4]string{"altered", "other", "x", "23"}
	_, cmd := m.Update(renderedClick(t, m.View(), "[ OK ]")())
	if cmd == nil {
		t.Fatal("approval missing")
	}
	if _, dup := m.Update(renderedClick(t, m.View(), "[ OK ]")()); dup != nil {
		t.Fatal("double approval")
	}
	m.Update(cmd())
	if b.input.Name != "demo" || b.input.Port != "22" {
		t.Fatal("review target changed", b.input)
	}
}
func TestConnectionsActiveHeaderAndFormGeometry(t *testing.T) {
	for _, size := range [][2]int{{76, 22}, {80, 24}, {76, 25}, {144, 42}} {
		b := connectionFixture()
		b.active = docker.Connection{Kind: "SSH", Address: "ssh://active.example", Identity: "old"}
		m := NewModel(context.Background(), b, "override", "old")
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.Update(physical(m, tea.KeyF2, 0)())
		if !strings.Contains(ansi.Strip(m.View().Content), "ssh://active.example") {
			t.Fatal("active endpoint missing")
		}
		m.startConnectionAdd()
		c := newCanvas(size[0], size[1])
		m.drawConnections(c)
		for i := 0; i < 4; i++ {
			found := false
			for _, h := range c.hits {
				if h.id == "connection-field" && h.index == i {
					found = true
					if h.y < 2 || h.y+h.h >= size[1]-4 {
						t.Fatal("field outside layout")
					}
				}
			}
			if !found {
				t.Fatal("field not drawn", i)
			}
		}
	}
}
func TestConnectionsRowClickOwnsFocusAndDuplicateListIgnored(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	cmd := physical(m, tea.KeyF2, 0)
	msg := cmd()
	m.Update(msg)
	m.connections.focus = 6
	m.Update(renderedClick(t, m.View(), "spare · Local")())
	if m.connections.focus != 0 {
		t.Fatal("row click did not take focus")
	}
	m.Update(msg)
	if m.connections.selected != 1 {
		t.Fatal("duplicate list retargeted row")
	}
	_, cmd = m.Update(renderedClick(t, m.View(), "[ Test ]")())
	if cmd == nil {
		t.Fatal("request missing")
	}
	if m.listConnections() != nil || m.connectionRequest("connect") != nil {
		t.Fatal("overlapping request")
	}
	m.Update(cmd())
}
func TestConnectionsSwitchInvalidatesEveryOldMessage(t *testing.T) {
	b := connectionFixture()
	b.next = docker.Docker{Endpoint: docker.Endpoint{Host: "ssh://demo.example"}}
	m := NewModel(context.Background(), b, "local", "old")
	oldList := m.refresh(docker.Containers)()
	oldPane := paneMsg{generation: m.pane.generation, content: "OLD"}
	oldSource := sourceMsg{generation: m.sourceGeneration, doc: &docker.ComposeDocument{Text: "OLD"}}
	oldPrepared := preparedMsg{generation: m.opGeneration}
	oldOperation := operationMsg{generation: m.opGeneration, output: "OLD"}
	oldHandoff := handoffMsg{generation: m.opGeneration}
	a, _ := docker.NewAction("start", fixtureRows()[0], "old")
	oldAction := actionMsg{action: a, generation: m.opGeneration}
	m.Update(physical(m, tea.KeyF2, 0)())
	_, cmd := m.Update(renderedClick(t, m.View(), "[ Connect ]")())
	m.Update(cmd())
	work, cancel := context.WithCancel(m.ctx)
	defer cancel()
	m.opCancel = cancel
	m.busy = true
	m.status = "new"
	m.source = &composeEditor{text: "new"}
	m.pane.mode = "detail"
	m.pane.content = "new"
	for _, msg := range []tea.Msg{oldList, oldPane, oldSource, oldPrepared, oldOperation, oldHandoff, oldAction} {
		_, cmd := m.Update(msg)
		if cmd != nil || work.Err() != nil || !m.busy || m.status != "new" || m.source.text != "new" || m.pane.content != "new" || len(m.rows[0]) != 0 {
			t.Fatalf("old %T changed new endpoint", msg)
		}
	}
	m.Close()
	if m.ctx.Err() == nil || m.sessionCtx.Err() == nil {
		t.Fatal("Close did not cancel new endpoint/session")
	}
}
func TestConnectionsDeadlineCancelAndListRetry(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	cmd := physical(m, tea.KeyF2, 0)
	b.err = errors.New("list unavailable")
	m.Update(cmd())
	if m.connections.loading || m.connections.err == "" {
		t.Fatal("list error hidden")
	}
	deadline, ok := b.request.Deadline()
	if !ok || time.Until(deadline) > 20*time.Second {
		t.Fatal("request unbounded")
	}
	b.err = nil
	cmd = key(m, "r")
	msg := cmd()
	key(m, "esc")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.Update(msg)
	if len(m.connections.rows) != 2 {
		t.Fatal("old list contaminated reopen")
	}
	m.Close()
	if b.request.Err() == nil {
		t.Fatal("Close did not cancel request")
	}
}
func TestConnectionsConfirmationFitMouseAndCapturedRemoval(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.startConnectionRemove()
	m.connections.rows[0].Identity = "replaced"
	if _, cmd := m.Update(renderedClick(t, m.View(), "[ OK ]")()); cmd != nil {
		t.Fatal("changed identity approved")
	}
	m.cancelConnectionForm()
	m.startConnectionRemove()
	ok := renderedClick(t, m.View(), "[ OK ]")
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	if _, cmd := m.Update(ok()); cmd != nil {
		t.Fatal("stale resized approval")
	}
	if m.submitConnectionMetadata() != nil {
		t.Fatal("hidden confirmation approved")
	}
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.connections.target.Address = strings.Repeat("long", 400)
	m.connections.rows[0] = m.connections.target
	if _, cmd := m.Update(renderedClick(t, m.View(), "[ OK ]")()); cmd != nil {
		t.Fatal("clipped mouse approval")
	}
}
func TestConnectionsLargeListPhysicalNavigation(t *testing.T) {
	b := connectionFixture()
	b.connections = nil
	for i := 0; i < 40; i++ {
		b.connections = append(b.connections, docker.Connection{Name: fmt.Sprintf("demo-%02d", i), Identity: fmt.Sprintf("id-%d", i), Kind: "SSH"})
	}
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	physical(m, tea.KeyEnd, 0)
	if !strings.Contains(ansi.Strip(m.View().Content), "demo-39") {
		t.Fatal("last row unreachable")
	}
	physical(m, tea.KeyHome, 0)
	physical(m, tea.KeyPgDown, 0)
	if m.connections.selected == 0 {
		t.Fatal("page down failed")
	}
	physical(m, tea.KeyPgUp, 0)
	if m.connections.selected != 0 {
		t.Fatal("page up failed")
	}
	wheel := m.View().OnMouse(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m.Update(wheel())
	if m.connections.selected != 1 {
		t.Fatal("actual wheel failed")
	}
}
func TestConnectionsClosedWheelCannotReachDashboard(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.rows[0] = fixtureRows()
	m.selected[0] = m.rows[0][0].Key
	m.Update(physical(m, tea.KeyF2, 0)())
	wheel := m.View().OnMouse(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	key(m, "esc")
	before := m.selected
	m.Update(wheel())
	if m.selected != before {
		t.Fatal("closed Connections wheel moved dashboard")
	}
}
func TestConnectionsCloseRejectsComputedSuccess(t *testing.T) {
	b := connectionFixture()
	b.next = docker.Docker{Endpoint: docker.Endpoint{Host: "ssh://demo.example"}}
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	cmd := m.connectionRequest("connect")
	msg := cmd()
	m.Close()
	_, next := m.Update(msg)
	if next != nil || m.endpoint != "old" || m.backend != b {
		t.Fatal("computed result applied after Model.Close")
	}
}
func TestConnectionsTransportHeaderAndEntryPolicy(t *testing.T) {
	for _, kind := range []string{"Local", "SSH"} {
		b := connectionFixture()
		b.active.Kind = kind
		m := NewModel(context.Background(), b, strings.Repeat("long-context", 10), "old")
		m.width = 76
		header := strings.Split(ansi.Strip(m.View().Content), "\n")[1]
		if !strings.Contains(header, kind) {
			t.Fatal("initial transport hidden by name", header)
		}
		m.busy = true
		v := m.View()
		_, cmd := m.Update(renderedClick(t, v, "[ Connections ]")())
		if cmd != nil || m.status != m.connectionBlockReason() {
			t.Fatal("sidebar policy not enforced")
		}
		click := renderedClick(t, m.View(), "[ Connections ]")().(clickMsg)
		if click.hit.disabled != m.connectionBlockReason() {
			t.Fatal("sidebar policy not rendered")
		}
	}
}
func TestConnectionsRemoteComposeHints(t *testing.T) {
	b := connectionFixture()
	b.active.Kind = "SSH"
	m := NewModel(context.Background(), b, "remote-demo", "old")
	m.section = docker.Compose
	key(m, "A")
	text := ansi.Strip(m.View().Content)
	if strings.Contains(text, "Local files only") || !strings.Contains(text, "Existing server directory") {
		t.Fatal("missing on-server Attach hint", text)
	}
	key(m, "esc")
	key(m, "n")
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "Local files only") {
		t.Fatal("Create should still describe local files", text)
	}
}
func TestConnectionsRefreshRetainsCapturedSelection(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	key(m, "down")
	b.connections = []docker.Connection{b.connections[1], b.connections[0]}
	m.Update(m.listConnections()())
	if m.connections.rows[m.connections.selected].Identity != "spare-id" {
		t.Fatal("refresh silently retargeted selection")
	}
}
func TestConnectionsQuitRejectsComputedSuccess(t *testing.T) {
	b := connectionFixture()
	b.next = docker.Docker{Endpoint: docker.Endpoint{Host: "ssh://demo.example"}}
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	msg := m.connectionRequest("connect")()
	physical(m, 'c', tea.ModCtrl)
	m.Update(msg)
	if m.endpoint != "old" {
		t.Fatal("queued result applied after Quit")
	}
}
func TestConnectionsMetadataCancelMouseCancelsRequest(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	m.startConnectionRemove()
	cmd := m.submitConnectionMetadata()
	if cmd == nil {
		t.Fatal("missing request")
	}
	m.Update(renderedClick(t, m.View(), "[ Cancel ]")())
	if m.connections != nil || !strings.Contains(m.status, "uncertain") {
		t.Fatal("working Cancel not functional")
	}
	m.Update(cmd())
	if len(b.calls) != 1 {
		t.Fatal("canceled queued command invoked provider")
	}
	if m.endpoint != "old" {
		t.Fatal("canceled request changed endpoint")
	}
}
func TestConnectionsFailureAndStaleResults(t *testing.T) {
	b := connectionFixture()
	m := NewModel(context.Background(), b, "local", "old")
	m.Update(physical(m, tea.KeyF2, 0)())
	_, cmd := m.Update(renderedClick(t, m.View(), "[ Connect ]")())
	if cmd == nil {
		t.Fatal("missing Connect")
	}
	b.err = errors.New("unreachable")
	msg := cmd()
	m.Update(msg)
	if m.endpoint != "old" || m.backend != b || !strings.Contains(ansi.Strip(m.View().Content), "unreachable") {
		t.Fatal("failure changed endpoint")
	}
	key(m, "esc")
	b.err = nil
	m.Update(physical(m, tea.KeyF2, 0)())
	m.Update(msg)
	if m.endpoint != "old" {
		t.Fatal("stale result switched endpoint")
	}
}
