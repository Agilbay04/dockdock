package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"os/exec"
	"testing"
)

type fakeOperations struct {
	fakeBackend
	drafts   []docker.Draft
	executed []docker.Operation
}

func (f *fakeOperations) Prepare(_ context.Context, d docker.Draft) (docker.Operation, error) {
	f.drafts = append(f.drafts, d)
	return docker.Operation{Draft: d, Args: []string{"container", "create", "--name", d.Values["name"], "--", d.Values["image"]}, Preview: []string{"Create " + d.Values["name"]}}, nil
}

func (f *fakeOperations) Execute(_ context.Context, o docker.Operation) (string, error) {
	f.executed = append(f.executed, o)
	return "Created demo-web", nil
}

func (f *fakeOperations) Interactive(context.Context, docker.Operation) (*exec.Cmd, error) {
	return nil, nil
}

func TestMouseFormsPasteAndDoubleSubmit(t *testing.T) {
	f := &fakeOperations{}
	f.rows = fixtureRows()
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.section = docker.Volumes
	m.Update(m.refresh(docker.Volumes)())
	m.Update(renderedClick(t, m.View(), "Actions")())
	m.Update(renderedClick(t, m.View(), "Create volume")())
	if m.form == nil {
		t.Fatal("no form")
	}
	m.Update(tea.PasteMsg{Content: "demo-volume"})
	key(m, "tab")
	key(m, "ctrl+u")
	m.Update(tea.PasteMsg{Content: "fixture-driver"})
	if m.form.values["name"] != "demo-volume" || m.form.values["driver"] != "fixture-driver" {
		t.Fatal("paste or field focus lost", m.form.values)
	}
	submit := renderedClick(t, m.View(), "Review")
	_, prepare := m.Update(submit())
	if prepare == nil || len(f.drafts) != 0 {
		t.Fatal("form preparation must be asynchronous")
	}
	m.Update(prepare())
	if m.pendingOp == nil || len(f.executed) != 0 {
		t.Fatal("missing captured confirmation")
	}
	v := m.View()
	confirm := renderedClick(t, v, "[ OK ]")
	_, run := m.Update(confirm())
	if run == nil {
		t.Fatal("click Confirm did not run")
	}
	if _, dup := m.Update(confirm()); dup != nil {
		t.Fatal("double-submit accepted")
	}
	m.Update(run())
	if len(f.executed) != 1 {
		t.Fatal("operation count", len(f.executed))
	}
}
