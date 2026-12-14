package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"errors"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

type diskBackend struct {
	fakeBackend
	requested docker.Resource
	ctx       context.Context
}

func (f *diskBackend) Detail(ctx context.Context, r docker.Resource) (string, error) {
	f.ctx = ctx
	f.requested = r
	f.views++
	return "Images\n  Total: 4 · Active: 2\n  Size: 3.4GB\n  Reclaimable: 1GB (29%)", nil
}

func TestDiskUsageButtonLoadingRefreshAndClose(t *testing.T) {
	m := NewModel(context.Background(), &diskBackend{}, "pinned-test", "endpoint")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	key(m, "/")
	click := renderedClick(t, m.View(), "[ Disk Usage ]")
	_, cmd := m.Update(click())
	if cmd == nil || m.filtering || m.pane.mode != "disk" {
		t.Fatal("disk button missing or did not blur search")
	}
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "Loading") || !strings.Contains(text, "Refresh") || !strings.Contains(text, "Close") {
		t.Fatal("missing visible loading/refresh/close", text)
	}
	if key(m, "r") != nil {
		t.Fatal("overlapping refresh")
	}
	m.Update(cmd())
	_, refresh := m.Update(renderedClick(t, m.View(), "[ Refresh ]")())
	if refresh == nil || !m.pane.loading {
		t.Fatal("manual refresh button")
	}
	m.Update(refresh())
	m.Update(renderedClick(t, m.View(), "[ Close ]")())
	if m.pane.mode != "" {
		t.Fatal("close button")
	}
	if !strings.Contains(m.helpText(), "g") || !strings.Contains(m.helpText(), "Disk Usage") || !strings.Contains(actionBar(docker.Containers), "g Disk Usage") {
		t.Fatal("missing help/shortcut discoverability")
	}
}

func TestDiskUsageScrollResizeAndStaleCancellation(t *testing.T) {
	f := &diskBackend{}
	m := NewModel(context.Background(), f, "pinned-test", "endpoint")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	cmd := key(m, "g")
	old := cmd()
	var content []string
	for i := 0; i < 45; i++ {
		content = append(content, fmt.Sprintf("Disk row %02d", i))
	}
	m.Update(paneMsg{generation: m.pane.generation, content: strings.Join(content, "\n")})
	for _, k := range []string{"down", "pgdown", "end"} {
		key(m, k)
	}
	if m.pane.offset != len(m.paneLines())-m.paneCapacity() || !strings.Contains(ansi.Strip(m.View().Content), "Disk row 44") {
		t.Fatal("bottom unreachable")
	}
	for _, size := range [][2]int{{40, 12}, {76, 22}, {144, 42}, {80, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		key(m, "end")
		text := ansi.Strip(m.View().Content)
		if !strings.Contains(text, "Disk row 44") {
			t.Fatalf("bottom lost at %v", size)
		}
		if len(strings.Split(text, "\n")) > size[1] {
			t.Fatal("too tall")
		}
		for _, line := range strings.Split(text, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Fatal("too wide")
			}
		}
	}
	key(m, "home")
	if m.pane.offset != 0 {
		t.Fatal("home")
	}
	m.Update(wheelMsg{token: m.modalID, owner: m.wheelOwner(), delta: 2, pane: true})
	if m.pane.offset != 2 {
		t.Fatal("wheel")
	}
	generation := m.pane.generation
	key(m, "esc")
	m.Update(old)
	if !errors.Is(f.ctx.Err(), context.Canceled) {
		t.Fatal("close did not cancel pending pane context")
	}
	if m.pane.mode != "" {
		t.Fatal("closed result reopened pane")
	}
	cmd = key(m, "g")
	m.Update(paneMsg{generation: generation, content: "stale"})
	if !m.pane.loading || m.pane.content != "" {
		t.Fatal("old result replaced newer request")
	}
	m.Update(cmd())
	refresh := key(m, "r")
	if refresh == nil || !m.pane.loading {
		t.Fatal("keyboard refresh")
	}
	key(m, "esc")
	msg := refresh().(paneMsg)
	m.Update(msg)
	if m.pane.mode != "" {
		t.Fatal("refresh reopened closed pane")
	}
	m.Update(key(m, "g")())
	m.Update(paneMsg{generation: m.pane.generation, err: errors.New("daemon unavailable\u001b[31m\u202e")})
	if m.pane.loading || strings.ContainsAny(m.pane.content, "\u001b\u202e") || !strings.Contains(m.pane.content, "daemon unavailable") {
		t.Fatal("unsafe error", m.pane)
	}
	if key(m, "r") == nil {
		t.Fatal("error not retryable")
	}
}

func TestDiskUsageGlobalShortcut(t *testing.T) {
	f := &diskBackend{}
	m := NewModel(context.Background(), f, "pinned-test", "endpoint")
	cmd := key(m, "g")
	if cmd == nil || m.pane.mode != "disk" || !m.pane.loading || f.views != 0 {
		t.Fatalf("disk pane not scheduled asynchronously: %+v", m.pane)
	}
	if !strings.Contains(m.pane.title, "pinned-test") {
		t.Fatal("missing pinned endpoint", m.pane.title)
	}
	m.Update(cmd())
	if f.requested.Kind != docker.Section(-1) || f.requested.Target != "" || !strings.Contains(m.pane.content, "3.4GB") {
		t.Fatal("wrong global request", f.requested, m.pane)
	}
	key(m, "esc")
	key(m, "/")
	key(m, "g")
	if m.filter[docker.Containers] != "g" || m.pane.mode != "" {
		t.Fatal("global key stole search input")
	}
	key(m, "esc")
	m.section = docker.Images
	key(m, "p")
	key(m, "g")
	if m.form == nil || m.form.values["reference"] != "g" || m.pane.mode != "" {
		t.Fatalf("global key stole form input: %+v", m.form)
	}
	m.form = nil
	m.source = &composeEditor{doc: &docker.ComposeDocument{Text: ""}}
	key(m, "g")
	if m.source.text != "g" || m.pane.mode != "" {
		t.Fatal("global key stole source editor input")
	}
}
