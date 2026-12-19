package tui

import (
	"context"
	"errors"
	"os/exec"
	"testing"

	"dockdock/internal/docker"
)

type handoffBackend struct {
	fakeBackend
	cliCalls int
	starts   int
}

func (b *handoffBackend) Prepare(_ context.Context, d docker.Draft) (docker.Operation, error) {
	return docker.Operation{Draft: d}, nil
}
func (b *handoffBackend) Execute(context.Context, docker.Operation) (string, error) { return "", nil }
func (b *handoffBackend) Interactive(context.Context, docker.Operation) (*exec.Cmd, error) {
	b.cliCalls++
	return exec.Command("true"), nil
}
func (b *handoffBackend) StartInteractiveExec(context.Context, docker.Operation, uint, uint) (docker.InteractiveExecSession, error) {
	b.starts++
	return nil, errors.New("fixture")
}

func TestContainerExecHandoffDoesNotStartCLIOrSessionBeforeTerminalRelease(t *testing.T) {
	b := &handoffBackend{}
	m := NewModel(context.Background(), b, "default", "endpoint")
	op := docker.Operation{Draft: docker.Draft{Kind: "container.exec"}, Interactive: true}
	msg := m.runOperation(op)()
	if b.cliCalls != 0 || b.starts != 0 {
		t.Fatalf("premature start: CLI=%d SDK=%d", b.cliCalls, b.starts)
	}
	handoff := msg.(handoffMsg)
	if handoff.bridge == nil {
		t.Fatal("missing SDK bridge")
	}
	if _, err := handoff.bridge.start(context.Background(), 24, 80); err == nil || b.starts != 1 {
		t.Fatalf("SDK start not routed: %v, starts=%d", err, b.starts)
	}
	_, cmd := m.Update(msg)
	if cmd == nil {
		t.Fatal("missing terminal handoff")
	}
}

func TestComposeExecRetainsCLIHandoff(t *testing.T) {
	b := &handoffBackend{}
	m := NewModel(context.Background(), b, "default", "endpoint")
	op := docker.Operation{Draft: docker.Draft{Kind: "compose.exec"}, Interactive: true}
	msg := m.runOperation(op)().(handoffMsg)
	if b.cliCalls != 1 || b.starts != 0 || msg.cmd == nil || msg.bridge != nil {
		t.Fatalf("unexpected compose routing: CLI=%d SDK=%d message=%+v", b.cliCalls, b.starts, msg)
	}
	_, cmd := m.Update(msg)
	if cmd == nil {
		t.Fatal("missing Compose handoff")
	}
}
