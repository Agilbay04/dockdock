package tui

import (
	"context"
	"dockdock/internal/docker"
	"fmt"
	"testing"
)

type failingPreparation struct{ fakeOperations }

func (f *failingPreparation) Prepare(_ context.Context, d docker.Draft) (docker.Operation, error) {
	return docker.Operation{}, fmt.Errorf("invalid image reference")
}

func TestFormValidationReturnsEditableCapturedInputs(t *testing.T) {
	f := &failingPreparation{}
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	var spec operationSpec
	for _, s := range specs(docker.Images) {
		if s.kind == "image.pull" {
			spec = s
		}
	}
	m.section = docker.Images
	m.openOperation(spec, docker.Resource{})
	m.form.values["reference"] = "example.test/demo:bad"
	m.form.focus = 1
	cmd := m.prepareDraft(docker.Draft{Kind: spec.kind, Values: m.form.values, Endpoint: m.endpoint})
	m.Update(cmd())
	if m.form == nil || m.form.values["reference"] != "example.test/demo:bad" || m.form.focus != 1 || m.form.error == "" {
		t.Fatal("validation discarded form inputs/focus")
	}
}
