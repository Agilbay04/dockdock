package tui

import (
	"context"
)

type composeRunner struct {
	calls   [][]string
	compose string
	labels  string
}

func (r *composeRunner) Run(_ context.Context, a ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, a...))
	for _, arg := range a {
		if arg == "compose" {
			return []byte(r.compose), nil
		}
		if arg == "container" {
			return []byte(r.labels), nil
		}
	}
	return nil, nil
}
