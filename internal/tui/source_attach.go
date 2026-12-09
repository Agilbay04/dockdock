package tui

import (
	"dockdock/internal/docker"
	"runtime"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) attachSource() tea.Cmd {
	e := m.source
	if e == nil || !e.picker || e.loading || e.saving {
		return nil
	}
	r := e.resource
	m.closeSource()
	spec := operationSpec{kind: "compose.attach", label: "Attach existing Compose files", section: docker.Compose, target: true, fields: []fieldSpec{
		field("directory", "Existing local directory", composeDirectoryHint(runtime.GOOS, false)),
		field("files", "Existing Compose files (ordered JSON array)", `Example: ["compose.yaml","override.yaml"] — metadata only; no Up/Create`),
	}}
	return m.openOperation(spec, r)
}
