package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

type remoteComposeBackend struct {
	connectionBackend
	opened  []int
	saved   []string
	verbs   []string
	text    string
	verbOut string
	err     error
}

func (b *remoteComposeBackend) RemoteComposeOpen(ctx context.Context, p docker.ComposeProject, index int) (*docker.ComposeDocument, error) {
	b.opened = append(b.opened, index)
	if b.err != nil {
		return nil, b.err
	}
	return &docker.ComposeDocument{Project: p, Index: index, Path: p.Files[index], Text: b.text}, nil
}

func (b *remoteComposeBackend) RemoteComposeSave(ctx context.Context, doc docker.ComposeDocument, text string) (*docker.ComposeDocument, error) {
	b.saved = append(b.saved, text)
	if b.err != nil {
		return nil, b.err
	}
	doc.Text = text
	return &doc, nil
}

func (b *remoteComposeBackend) RemoteComposeVerb(ctx context.Context, p docker.ComposeProject, verb string) (string, error) {
	b.verbs = append(b.verbs, verb)
	if b.err != nil {
		return "", b.err
	}
	return b.verbOut, nil
}

// Local editor behavior for explicitly bound projects stays on the local path.
func (b *remoteComposeBackend) OpenComposeFile(ctx context.Context, p docker.ComposeProject, index int) (*docker.ComposeDocument, error) {
	return &docker.ComposeDocument{Project: p, Index: index, Path: p.Files[index], Text: b.text}, nil
}

func (b *remoteComposeBackend) SaveComposeFile(ctx context.Context, doc docker.ComposeDocument, text string) (*docker.ComposeDocument, error) {
	doc.Text = text
	return &doc, nil
}

func remoteComposeFixture() (*remoteComposeBackend, docker.Resource) {
	b := &remoteComposeBackend{text: "services:\n  web:\n    image: demo\n", verbOut: "remote ps output"}
	b.active = docker.Connection{Name: "lab", Kind: "SSH", Address: "ssh://ops@lab.example.test:2222", Identity: "lab-id"}
	p := docker.ComposeProject{Name: "app", Directory: "/srv/app", Files: []string{"/srv/app/docker-compose.yml"}, Endpoint: "old"}
	r := docker.Resource{Kind: docker.Compose, Key: "app", ID: "app", Name: "app", Target: "app", Project: &p, State: "running(1), exited(1)"}
	return b, r
}

func remoteComposeModel(b *remoteComposeBackend, r docker.Resource) *Model {
	m := NewModel(context.Background(), b, "lab", "old")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{r}
	m.selected[docker.Compose] = "app"
	return m
}

// Source on an SSH-endpoint project without local binding opens the explicit
// remote mode: the banner names the server and every verb reviews with the
// exact server, remote directory/files and verb before anything runs.
func TestRemoteComposeBannerAndVerbReviewVertical(t *testing.T) {
	b, r := remoteComposeFixture()
	m := remoteComposeModel(b, r)
	key(m, "e")
	if m.remote == nil {
		t.Fatal("explicit remote mode not opened")
	}
	text := ansi.Strip(m.View().Content)
	for _, s := range []string{"Compose runs on server lab", "app", "/srv/app", "docker-compose.yml", "[ Edit remote ]", "[ Up ]", "[ Down ]", "[ Start ]", "[ Stop ]", "[ Close ]"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing remote banner/control", s, text)
		}
	}
	m.Update(renderedClick(t, m.View(), "[ Up ]")())
	if m.remote.mode != "verb" {
		t.Fatal("verb review not open")
	}
	text = ansi.Strip(m.View().Content)
	for _, s := range []string{"server lab", "up", "/srv/app", "docker-compose.yml", "server", "[ OK ]", "[ Cancel ]"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing review detail", s, text)
		}
	}
	// Captured review defaults to Cancel: Enter runs nothing.
	key(m, "enter")
	if len(b.verbs) != 0 || m.remote.mode != "" {
		t.Fatal("default Cancel ran verb", b.verbs, m.remote.mode)
	}
	// Approved review runs exactly the fixed verb once, asynchronously.
	m.Update(renderedClick(t, m.View(), "[ Up ]")())
	key(m, "tab")
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("verb not asynchronous")
	}
	if len(b.verbs) != 0 {
		t.Fatal("synchronous verb")
	}
	_, pane := m.Update(cmd())
	if len(b.verbs) != 1 || b.verbs[0] != "up" {
		t.Fatal("wrong verb", b.verbs)
	}
	m.Update(pane())
	if !strings.Contains(ansi.Strip(m.View().Content), "remote ps output") {
		t.Fatal("verb output hidden")
	}
}

// Edit remote fetches into the existing editor; Save pushes back with the
// captured project and the dirty close keeps its default-Cancel prompt.
func TestRemoteComposeEditRemoteAndSaveVertical(t *testing.T) {
	b, r := remoteComposeFixture()
	m := remoteComposeModel(b, r)
	key(m, "e")
	m.Update(renderedClick(t, m.View(), "[ Edit remote ]")())
	if m.source == nil || !m.source.remote || !m.source.picker {
		t.Fatal("remote editor not opened", m.source)
	}
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("remote fetch not asynchronous")
	}
	if len(b.opened) != 0 {
		t.Fatal("synchronous remote fetch")
	}
	m.Update(cmd())
	if len(b.opened) != 1 || m.source.doc == nil || m.source.doc.Text != b.text {
		t.Fatal("remote fetch wrong", b.opened, m.source.doc)
	}
	key(m, "e")
	m.Update(tea.PasteMsg{Content: "# edited\n"})
	cmd = key(m, "ctrl+s")
	if cmd == nil {
		t.Fatal("remote Save absent")
	}
	m.Update(cmd())
	if len(b.saved) != 1 || b.saved[0] != "# edited\n"+b.text {
		t.Fatal("remote save wrong", b.saved)
	}
	if m.source.dirty() || m.source.err != "" {
		t.Fatal("remote save failed", m.source.err)
	}
	// Dirty close remains default-Cancel before any switch.
	key(m, "e")
	key(m, "#")
	key(m, "esc")
	if !m.source.discard {
		t.Fatal("no dirty prompt")
	}
	key(m, "enter")
	if m.source == nil || m.source.discard {
		t.Fatal("default Cancel lost the editor")
	}
}

// Explicit local binding keeps local behavior untouched: the remote channel is
// never opened for registered projects.
func TestRemoteComposeBoundProjectKeepsLocalBehavior(t *testing.T) {
	b, r := remoteComposeFixture()
	p := *r.Project
	p.Registered = true
	r.Project = &p
	m := remoteComposeModel(b, r)
	key(m, "e")
	if m.remote != nil {
		t.Fatal("bound project opened remote mode")
	}
	if m.source == nil || !m.source.picker {
		t.Fatal("local editor flow changed")
	}
	if len(b.opened) != 0 || len(b.verbs) != 0 {
		t.Fatal("remote channel touched for bound project", b.opened, b.verbs)
	}
}

// The remote dialogs fully fit at minimum and normal sizes; below minimum,
// approval is refused while Cancel/Esc stay available.
func TestRemoteComposeDialogsFitMinimumSizes(t *testing.T) {
	for _, size := range [][2]int{{76, 22}, {80, 24}, {76, 25}} {
		b, r := remoteComposeFixture()
		m := remoteComposeModel(b, r)
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		key(m, "e")
		text := ansi.Strip(m.View().Content)
		for _, line := range strings.Split(text, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("menu overflow", size)
			}
		}
		for _, label := range []string{"[ Edit remote ]", "[ Up ]", "[ Down ]", "[ Start ]", "[ Stop ]", "[ Close ]"} {
			if renderedClick(t, m.View(), label) == nil {
				t.Fatal("not mouse-reachable", label, size)
			}
		}
		m.Update(renderedClick(t, m.View(), "[ Down ]")())
		if !m.remoteConfirmFits() {
			t.Fatal("verb review does not fit", size)
		}
		for _, line := range m.remoteReviewLines() {
			if !strings.Contains(ansi.Strip(m.View().Content), line) {
				t.Fatal("review line clipped", line, size)
			}
		}
		for _, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("review overflow", size)
			}
		}
	}
	b, r := remoteComposeFixture()
	m := remoteComposeModel(b, r)
	key(m, "e")
	m.Update(renderedClick(t, m.View(), "[ Down ]")())
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 12})
	key(m, "tab")
	if cmd := key(m, "enter"); cmd != nil {
		t.Fatal("clipped approval executed")
	}
	key(m, "esc")
	if m.remote == nil || m.remote.mode != "" {
		t.Fatal("Esc blocked below minimum")
	}
}
