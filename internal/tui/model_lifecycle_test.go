package tui

import (
	"context"
	"testing"
)

func TestModelCloseCancelsOutstandingWork(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.Close()
	m.Close()
	if m.ctx.Err() != context.Canceled {
		t.Fatal("model close did not cancel outstanding work", m.ctx.Err())
	}
}
