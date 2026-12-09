package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateDraftCancelAndFailedSaveRetainNoFiles(t *testing.T) {
	for _, mode := range []string{"discard", "stale-save"} {
		t.Run(mode, func(t *testing.T) {
			d, _ := editorFixture(t)
			d.Store = &docker.Registry{Path: filepath.Join(t.TempDir(), "private", "projects.json")}
			d.Exec = &composeRunner{compose: "[]"}
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "draft")
			o, err := d.Prepare(ctx, docker.Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "cancel-demo", "directory": path}})
			if err != nil {
				t.Fatal(err)
			}
			doc, err := d.CreateComposeDraft(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			m := NewModel(ctx, d, "fixture", d.Endpoint.Identity())
			m.width = 144
			m.height = 42
			m.section = docker.Compose
			m.source = &composeEditor{doc: doc, project: doc.Project, text: doc.Text}
			m.Update(tea.PasteMsg{Content: "# unsaved\n"})
			if mode == "discard" {
				key(m, "esc")
				if !m.source.discard || m.source.discardOK {
					t.Fatal("discard not default Cancel")
				}
				key(m, "tab")
				key(m, "enter")
				if m.source != nil {
					t.Fatal("discard did not close")
				}
			} else {
				os.Mkdir(path, 0700)
				cmd := key(m, "ctrl+s")
				m.Update(cmd())
				if m.source.err == "" || m.source.saving || m.source.text != "# unsaved\nservices: {}\n" {
					t.Fatal("failed save lost dirty draft")
				}
				m.Update(sourceMsg{generation: m.sourceGeneration - 1, doc: &docker.ComposeDocument{Text: "stale"}, save: true})
				if m.source.text == "stale" {
					t.Fatal("stale source result applied")
				}
			}
			if _, err := os.Lstat(filepath.Join(path, "compose.yaml")); !os.IsNotExist(err) {
				t.Fatal("cancel/failure wrote file")
			}
			if rows, _ := d.Store.Read(); len(rows) != 0 {
				t.Fatal("cancel/failure wrote metadata")
			}
		})
	}
}

func TestComposeToolbarCreateOpensCreateNotAttach(t *testing.T) {
	m := NewModel(context.Background(), &fakeOperations{}, "fixture", "endpoint")
	m.section = docker.Compose
	m.width = 144
	m.height = 42
	m.Update(renderedClick(t, m.View(), "[ Create Compose ]")())
	if m.form == nil || m.form.spec.kind != "compose.create" {
		t.Fatal("Create toolbar routed to Attach")
	}
}

func TestCreateComposeOpensImmediateEditorAndSavesWithoutLiveRow(t *testing.T) {
	d, _ := editorFixture(t)
	d.Store = &docker.Registry{Path: filepath.Join(t.TempDir(), "private", "projects.json")}
	d.Exec = &composeRunner{compose: "[]"}
	m := NewModel(context.Background(), d, "fixture", d.Endpoint.Identity())
	m.width = 144
	m.height = 42
	m.section = docker.Compose
	var spec operationSpec
	for _, s := range specs(docker.Compose) {
		if s.kind == "compose.create" {
			spec = s
		}
	}
	if spec.kind == "" {
		t.Fatal("missing Create Compose action")
	}
	m.openOperation(spec, docker.Resource{})
	path := filepath.Join(t.TempDir(), "draft")
	m.form.values["name"] = "draft-demo"
	m.form.values["directory"] = path
	m.form.focus = len(spec.fields)
	cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("review missing")
	}
	m.Update(cmd())
	if m.pendingOp == nil || m.confirmOK {
		t.Fatal("review must default Cancel")
	}
	key(m, "tab")
	cmd = key(m, "enter")
	if cmd == nil {
		t.Fatal("approve missing")
	}
	m.Update(cmd())
	if m.source == nil || m.source.preview || m.source.picker || !m.source.doc.New {
		t.Fatal("approved Create did not immediately open editable draft")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "DRAFT: Nothing written until Save; discard leaves nothing") {
		t.Fatal("draft persistence scope not visible in editor")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("draft wrote early")
	}
	m.Update(tea.PasteMsg{Content: "# edited\n"})
	cmd = key(m, "ctrl+s")
	if cmd == nil {
		t.Fatal("draft save incorrectly requires live discovery row")
	}
	m.Update(cmd())
	if m.source.err != "" || m.source.doc.New {
		t.Fatal("Save failed", m.source.err)
	}
	if _, err := os.Stat(filepath.Join(path, "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	key(m, "esc")
	if m.source != nil {
		t.Fatal("saved draft remained falsely dirty")
	}
}

func TestComposeActionsOfferLocalAttachWithoutSelectedResource(t *testing.T) {
	m := NewModel(context.Background(), &fakeOperations{}, "fixture", "endpoint")
	m.section = docker.Compose
	var found bool
	for _, s := range specs(docker.Compose) {
		if s.kind == "compose.local.attach" {
			found = true
			m.openOperation(s, docker.Resource{})
			if m.form == nil || m.form.spec.target || len(m.form.spec.fields) != 3 {
				t.Fatal("local Attach must accept name, directory, ordered files without selection")
			}
		}
	}
	if !found {
		t.Fatal("Compose Actions missing Attach directory")
	}
	for _, s := range specs(docker.Containers) {
		if !s.target {
			t.Fatal("containers must remain existing-only")
		}
	}
}
