package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/muesli/cancelreader"
)

// execBridgeSession is the attached SDK TTY stream. Closing it must unblock
// reads and writes; Resize must honor its context.
type execBridgeSession interface {
	io.ReadWriteCloser
	Resize(context.Context, uint, uint) error
}

type sdkExecBridge struct {
	ctx            context.Context
	start          func(context.Context, uint, uint) (execBridgeSession, error)
	stdin          io.Reader
	stdout, stderr io.Writer
}

var _ tea.ExecCommand = (*sdkExecBridge)(nil)

func (b *sdkExecBridge) SetStdin(r io.Reader)  { b.stdin = r }
func (b *sdkExecBridge) SetStdout(w io.Writer) { b.stdout = w }
func (b *sdkExecBridge) SetStderr(w io.Writer) { b.stderr = w }

func (b *sdkExecBridge) Run() (result error) {
	if b.ctx == nil || b.start == nil || b.stdout == nil {
		return errors.New("invalid exec bridge")
	}
	f, ok := b.stdin.(cancelreader.File)
	if !ok || !term.IsTerminal(f.Fd()) {
		return errors.New("interactive exec requires terminal input")
	}
	if err := b.ctx.Err(); err != nil {
		return err
	}
	width, height, err := term.GetSize(f.Fd())
	if err != nil {
		return err
	}
	if width <= 0 || height <= 0 {
		return errors.New("invalid terminal size")
	}
	state, err := term.MakeRaw(f.Fd())
	if err != nil {
		return err
	}
	defer func() {
		if err := term.Restore(f.Fd(), state); err != nil {
			result = errors.Join(result, fmt.Errorf("restore terminal: %w", err))
		}
	}()
	reader, err := cancelreader.NewReader(f)
	if err != nil {
		return err
	}
	defer reader.Close()
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	session, err := b.start(ctx, uint(height), uint(width))
	if err != nil {
		return err
	}
	defer session.Close()
	inputDone := make(chan struct{})
	go func() { defer close(inputDone); _, _ = io.Copy(session, reader) }()
	outputDone := make(chan error, 1)
	go func() { _, e := io.Copy(b.stdout, session); outputDone <- e }()
	resizeDone := make(chan struct{})
	go func() {
		defer close(resizeDone)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		oldW, oldH := width, height
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				w, h, e := term.GetSize(f.Fd())
				if e != nil || w <= 0 || h <= 0 || (w == oldW && h == oldH) {
					continue
				}
				resizeCtx, stop := context.WithTimeout(ctx, 2*time.Second)
				e = session.Resize(resizeCtx, uint(h), uint(w))
				stop()
				if e == nil {
					oldW, oldH = w, h
				}
			}
		}
	}()
	outputFinished := false
	select {
	case err = <-outputDone:
		outputFinished = true
	case <-ctx.Done():
		err = ctx.Err()
	}
	cancel()
	_ = session.Close()
	reader.Cancel()
	<-inputDone
	<-resizeDone
	// Do not let a pending output copy write into Bubble Tea after handoff.
	if !outputFinished {
		<-outputDone
	}
	if ctxErr := b.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return err
}
