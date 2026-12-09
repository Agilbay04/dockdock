package tui

import (
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestFormReviewRefusesDisappearedSelectedTarget(t *testing.T) {
	f := &fakeOperations{}
	f.rows = fixtureRows()
	m := NewModel(context.Background(), f, "default", "endpoint")
	m.width = 120
	m.height = 40
	m.Update(m.refresh(docker.Containers)())
	var rename operationSpec
	for _, s := range specs(docker.Containers) {
		if s.kind == "container.rename" {
			rename = s
		}
	}
	m.openOperation(rename, m.current())
	m.form.values["name"] = "example-renamed"
	f.rows = nil
	m.Update(m.refresh(docker.Containers)())
	if cmd := m.prepareDraft(docker.Draft{Kind: "container.rename", Resource: m.form.resource, Values: m.form.values, Endpoint: m.endpoint}); cmd != nil {
		t.Fatal("disappeared form target accepted")
	}
	if !strings.Contains(m.status, "changed") {
		t.Fatal("missing target-change diagnostic", m.status)
	}
}
