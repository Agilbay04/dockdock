package tui

import (
	"context"
)

type recordingRunner struct {
	calls  [][]string
	output []byte
	err    error
}

func (r *recordingRunner) Run(_ context.Context, a ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, a...))
	if len(a) >= 2 && a[0] == "context" && a[1] == "show" {
		return []byte("default\n"), r.err
	}
	if len(a) >= 2 && a[0] == "context" && a[1] == "inspect" {
		return []byte(`[{"Name":"default","Endpoints":{"docker":{"Host":"unix:///example.test/docker.sock"}}}]`), r.err
	}
	return r.output, r.err
}
