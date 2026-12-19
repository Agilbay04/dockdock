package tui

import (
	"context"
	"testing"

	"dockdock/internal/docker"
)

type closingBackend struct {
	*fakeBackend
	closes int
}

func (b *closingBackend) Close() error { b.closes++; return nil }

func TestSwitchConnectionClosesOldBackend(t *testing.T) {
	b := &closingBackend{fakeBackend: &fakeBackend{}}
	m := NewModel(context.Background(), b, "default", "endpoint")
	m.applyConnection(connectionResultMsg{next: docker.Docker{}})
	if b.closes != 1 {
		t.Fatalf("old backend closed %d times", b.closes)
	}
	m.Close()
}

func TestModelCloseClosesBackendOnce(t *testing.T) {
	b := &closingBackend{fakeBackend: &fakeBackend{}}
	m := NewModel(context.Background(), b, "default", "endpoint")
	m.Close()
	m.Close()
	if b.closes != 1 {
		t.Fatalf("backend closed %d times", b.closes)
	}
}

func TestModelCloseCancelsOutstandingWork(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.Close()
	m.Close()
	if m.ctx.Err() != context.Canceled {
		t.Fatal("model close did not cancel outstanding work", m.ctx.Err())
	}
}
