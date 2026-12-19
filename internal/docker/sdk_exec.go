package docker

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"

	"github.com/moby/moby/client"
)

// sdkExecSession is a raw container PTY stream. The caller owns terminal raw
// mode, restoration, input copying, resizing and Close; no local PTY is created.
// Cancellation closes the attachment but does not guarantee the remote process
// has exited. Output is untrusted terminal data and is not sanitized here.
type sdkExecSession struct {
	conn    io.ReadWriteCloser
	reader  io.Reader
	client  *client.Client
	control *client.Client
	id      string
	stop    func() bool
	once    sync.Once
}

type ownedExecSession struct {
	*sdkExecSession
	owner *sdkAdapter
	once  sync.Once
}

func (s *ownedExecSession) Close() error {
	var err error
	s.once.Do(func() {
		err = s.sdkExecSession.Close()
		if e := s.owner.Close(); err == nil {
			err = e
		}
	})
	return err
}

// StartInteractiveExec revalidates the approved operation immediately before
// opening the pinned endpoint. The returned session owns its SDK transport.
func (d Docker) StartInteractiveExec(ctx context.Context, o Operation, height, width uint) (InteractiveExecSession, error) {
	if !o.Interactive || o.Draft.Kind != "container.exec" {
		return nil, fmt.Errorf("not an interactive container exec")
	}
	if err := d.validateOperation(ctx, o); err != nil {
		return nil, err
	}
	if err := resourceTarget(o.Draft.Resource, Containers); err != nil {
		return nil, err
	}
	args, err := jsonArgs(o.Draft.Values["argv"], "exec argv")
	if err != nil || len(args) == 0 || args[0] == "" {
		return nil, fmt.Errorf("invalid exec command")
	}
	t, err := newSDKTransport(d)
	if err != nil {
		return nil, err
	}
	a, err := newSDKAdapter(t.host, t.httpClient)
	if err != nil {
		return nil, err
	}
	s, err := a.startSDKExecOptions(ctx, t, o.Draft.Resource.ID, args, o.Draft.Values["user"], o.Draft.Values["workdir"], height, width)
	if err != nil {
		_ = a.Close()
		return nil, err
	}
	return &ownedExecSession{sdkExecSession: s, owner: a}, nil
}

func (s *sdkExecSession) Read(p []byte) (int, error)  { return s.reader.Read(p) }
func (s *sdkExecSession) Write(p []byte) (int, error) { return s.conn.Write(p) }
func (s *sdkExecSession) Close() error {
	var err error
	s.once.Do(func() {
		if s.stop != nil {
			s.stop()
		}
		err = s.conn.Close()
		_ = s.client.Close()
	})
	return err
}
func (s *sdkExecSession) Resize(ctx context.Context, height, width uint) error {
	if height == 0 || width == 0 {
		return fmt.Errorf("invalid terminal size")
	}
	_, err := s.control.ExecResize(ctx, s.id, client.ExecResizeOptions{Height: height, Width: width})
	return err
}

// startSDKExec starts an interactive TTY using the pinned transport. Use Read,
// Write, Resize and Close to integrate with a terminal handoff. The SDK's
// hijack reads directly from a dialer, bypassing the normal bounded response
// transport; using its hijacked Reader preserves bytes buffered with the 101.
func (s *sdkAdapter) startSDKExec(ctx context.Context, t *sdkTransport, target string, command []string, height, width uint) (*sdkExecSession, error) {
	return s.startSDKExecOptions(ctx, t, target, command, "", "", height, width)
}

func (s *sdkAdapter) startSDKExecOptions(ctx context.Context, t *sdkTransport, target string, command []string, user, workdir string, height, width uint) (*sdkExecSession, error) {
	if t == nil || t.transport == nil || len(command) == 0 || height == 0 || width == 0 {
		return nil, fmt.Errorf("invalid exec configuration")
	}
	if err := sdkActionID(target); err != nil {
		return nil, err
	}
	result, err := s.client.ExecCreate(ctx, target, client.ExecCreateOptions{Cmd: command, User: user, WorkingDir: workdir, TTY: true, AttachStdin: true, AttachStdout: true, AttachStderr: true, ConsoleSize: client.ConsoleSize{Height: height, Width: width}})
	if err != nil {
		return nil, err
	}
	if result.ID == "" {
		return nil, fmt.Errorf("empty exec ID")
	}
	transport := t.transport.Clone()
	dial := transport.DialContext
	if dial == nil {
		return nil, fmt.Errorf("SDK exec dialer unavailable")
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if t.closed.Load() {
			return nil, fmt.Errorf("SDK transport closed")
		}
		if err := t.docker.verify(ctx); err != nil {
			return nil, err
		}
		return dial(ctx, network, address)
	}
	c, err := client.New(client.WithHost(t.host), client.WithHTTPClient(&http.Client{Transport: transport}))
	if err != nil {
		return nil, err
	}
	attached, err := c.ExecAttach(ctx, result.ID, client.ExecAttachOptions{TTY: true, ConsoleSize: client.ConsoleSize{Height: height, Width: width}})
	if err != nil {
		c.Close()
		return nil, err
	}
	session := &sdkExecSession{conn: attached.Conn, reader: attached.Reader, client: c, control: s.client, id: result.ID}
	session.stop = context.AfterFunc(ctx, func() { _ = attached.Conn.Close() })
	return session, nil
}
