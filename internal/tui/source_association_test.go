package tui

import (
	"context"
	"dockdock/internal/docker"
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func discoveredFixture(t *testing.T) (docker.Docker, docker.ComposeProject, *composeRunner) {
	t.Helper()
	d, p := editorFixture(t)
	d.Store = &docker.Registry{Path: filepath.Join(t.TempDir(), "projects.json")}
	p.Registered = false
	b, _ := json.Marshal([]map[string]string{{"Name": p.Name, "Status": "running(1)", "ConfigFiles": strings.Join(p.Files, ",")}})
	runner := &composeRunner{compose: string(b)}
	d.Exec = runner
	return d, p, runner
}

func TestDiscoveredSourceExplicitPreviewRevalidatesMapping(t *testing.T) {
	d, p, runner := discoveredFixture(t)
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	rows, err := d.List(context.Background(), docker.Compose)
	if err != nil {
		t.Fatal(err)
	}
	m.rows[docker.Compose] = rows
	m.Update(renderedClick(t, m.View(), "[ Source ]")())
	if m.source == nil {
		t.Fatal("existing discovered local project blocked by registration gate")
	}
	if m.source.doc != nil {
		t.Fatal("Source read without Preview")
	}
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("Preview not wired")
	}
	m.Update(cmd())
	if m.source.doc == nil {
		t.Fatal("explicit preview failed", m.source.err)
	}
	key(m, "e")
	key(m, "#")
	runner.compose = "[]"
	if cmd = key(m, "ctrl+s"); cmd != nil {
		m.Update(cmd())
	}
	if m.source.err == "" || !m.source.dirty() {
		t.Fatal("stale discovery save accepted")
	}
	b, _ := os.ReadFile(p.Files[0])
	if strings.HasPrefix(string(b), "#") {
		t.Fatal("stale save wrote file")
	}
}

func TestUnavailableSourceVisiblePathAndLocate(t *testing.T) {
	d, p, runner := discoveredFixture(t)
	p.Files = []string{filepath.Join(t.TempDir(), "missing", "compose.yaml")}
	p.Directory = filepath.Dir(p.Files[0])
	b, _ := json.Marshal([]map[string]string{{"Name": p.Name, "ConfigFiles": p.Files[0]}})
	runner.compose = string(b)
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	m.rows[docker.Compose], _ = d.List(context.Background(), docker.Compose)
	key(m, "e")
	if m.source == nil {
		t.Fatal("missing source silently footer-only")
	}
	v := ansi.Strip(m.View().Content)
	for _, s := range []string{p.Files[0], "unavailable", "Attach existing"} {
		if !strings.Contains(v, s) {
			t.Fatalf("visible modal missing %q", s)
		}
	}
	if cmd := key(m, "enter"); cmd != nil {
		m.Update(cmd())
	}
	if strings.Contains(ansi.Strip(m.View().Content), "Register") {
		t.Fatal("unavailable source still requires removed Register flow")
	}

}

func TestAttachExistingFilesReviewsCapturedMappingOnly(t *testing.T) {
	d, p, runner := discoveredFixture(t)
	ctx := context.Background()
	m := NewModel(ctx, d, "default", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	m.rows[docker.Compose], _ = d.List(ctx, docker.Compose)
	key(m, "e")
	m.Update(renderedClick(t, m.View(), "[ Attach existing ]")())
	if m.form == nil || m.form.spec.kind != "compose.attach" {
		t.Fatal("Locate/Attach not wired")
	}
	// Only path fields, never an editable/new project name.
	if len(m.form.spec.fields) != 2 {
		t.Fatal("attachment is a create/register flow")
	}
	dir := t.TempDir()
	first := filepath.Join(dir, "base.yaml")
	second := filepath.Join(dir, "override.yaml")
	os.WriteFile(first, []byte("services: {}\n"), 0640)
	os.WriteFile(second, []byte("services: {}\n"), 0600)
	files, _ := json.Marshal([]string{second, first})
	m.form.values["directory"] = dir
	m.form.values["files"] = string(files)
	_, cmd := m.Update(renderedClick(t, m.View(), "[ Review ]")())
	if cmd == nil {
		t.Fatal("Review")
	}
	m.Update(cmd())
	if m.pendingOp == nil {
		t.Fatal("missing path review", m.status)
	}
	v := ansi.Strip(m.View().Content)
	// Long absolute paths can wrap inside a basename. Reassemble only rendered
	// modal content, excluding adjacent panes and cell padding.
	pw := min(100, m.width-6)
	ph := min(m.height-4, len(m.operationConfirmLines())+5)
	px, py := (m.width-pw)/2, (m.height-ph)/2
	screen := strings.Split(v, "\n")
	compact := ""
	for i := range m.operationConfirmLines() {
		if i < ph-4 {
			compact += strings.TrimSpace(ansi.Cut(screen[py+1+i], px+2, px+pw-2))
		}
	}
	if !strings.Contains(v, p.Name) || !strings.Contains(compact, "override.yaml") {
		t.Fatal("mapping review missing", v)
	}
	_, cmd = m.Update(renderedClick(t, m.View(), "[ OK ]")())
	if cmd == nil {
		t.Fatal("Attach approval")
	}
	m.Update(cmd())
	attached, err := d.Store.Read()
	if err != nil || len(attached) != 1 || attached[0].Name != p.Name || attached[0].Files[0] != second {
		t.Fatal("association not persisted", err)
	}
	for _, call := range runner.calls {
		args := strings.Join(call, " ")
		if strings.Contains(args, " up") || strings.Contains(args, " create") {
			t.Fatal("association created Docker project")
		}
	}
	rows, _ := d.List(ctx, docker.Compose)
	o, err := d.Prepare(ctx, docker.Draft{Kind: "compose.up", Resource: rows[0], Endpoint: d.Endpoint.Identity()})
	if err != nil || o.Project.Files[0] != second || o.Project.Files[1] != first {
		t.Fatal("Up mapping diverged", err)
	}
}

func TestSourcePickerLastFileDoesNotOverlapWarnings(t *testing.T) {
	d, p := editorFixture(t)
	for i := 1; i < 16; i++ {
		path := filepath.Join(p.Directory, fmt.Sprintf("override-%02d.yaml", i))
		os.WriteFile(path, []byte("services: {}\n"), 0600)
		p.Files = append(p.Files, path)
	}
	d.Store.Register(context.Background(), p)
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 90
	m.height = 22
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
	key(m, "e")
	for i := 0; i < 15; i++ {
		key(m, "down")
	}
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "override-15.yaml") {
		t.Fatal("selected file hidden behind footer warning")
	}
	m.Update(renderedClick(t, m.View(), "override-15.yaml")())
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("last file not selectable")
	}
	m.Update(cmd())
	if m.source.doc == nil || m.source.doc.Index != 15 {
		t.Fatal("wrong source file")
	}
}

func TestUnavailableLongSourcePathCanBeReviewedWithoutClipping(t *testing.T) {
	d, p := editorFixture(t)
	p.Files = []string{filepath.Join(t.TempDir(), strings.Repeat("segment-", 40), "compose.yaml")}
	p.Directory = filepath.Dir(p.Files[0])
	m := NewModel(context.Background(), d, "default", d.Endpoint.Identity())
	m.width = 90
	m.height = 22
	m.section = docker.Compose
	m.rows[docker.Compose] = []docker.Resource{{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}}
	key(m, "e")
	key(m, "pgdown")
	if m.source.offset == 0 {
		t.Fatal("long source path cannot scroll")
	}
	key(m, "end")
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "Remote paths") || !strings.Contains(v, "PgUp/PgDn") {
		t.Fatal("path reason/hints unreachable")
	}
}
