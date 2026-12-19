package docker

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// sdkTransport pins the selected endpoint and owns its HTTP connections.
type sdkTransport struct {
	host       string
	httpClient *http.Client
	transport  *http.Transport
	closed     atomic.Bool
	docker     Docker
	mu         sync.Mutex
	conns      map[*sdkSSHConn]struct{}
	localConns map[*sdkLocalConn]struct{}
}

func newSDKTransport(d Docker) (*sdkTransport, error) {
	e := d.Endpoint
	address := e.Host
	if e.Context != "" {
		if d.Exec == nil || e.fingerprint == ([32]byte{}) {
			return nil, fmt.Errorf("pinned context verification required")
		}
		address = e.address
	}
	if e.executionAddress != "" {
		address = e.executionAddress
	}
	kind, _, disabled := endpointAddress(address)
	if disabled != "" {
		return nil, fmt.Errorf("unsupported SDK endpoint transport")
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("unsupported SDK endpoint transport")
	}
	t := &sdkTransport{host: address, docker: d, conns: make(map[*sdkSSHConn]struct{}), localConns: make(map[*sdkLocalConn]struct{})}
	var dial func(context.Context, string, string) (net.Conn, error)
	switch kind {
	case "Local":
		if u.Scheme == "npipe" {
			pipe, err := sdkNamedPipePath(u)
			if err != nil {
				return nil, err
			}
			t.host = "http://docker"
			dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
				ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				conn, err := sdkDialNamedPipe(ctx, pipe)
				if err != nil {
					return nil, err
				}
				tracked := &sdkLocalConn{Conn: conn, owner: t}
				t.mu.Lock()
				if t.closed.Load() {
					t.mu.Unlock()
					conn.Close()
					return nil, fmt.Errorf("SDK transport closed")
				}
				t.localConns[tracked] = struct{}{}
				t.mu.Unlock()
				return tracked, nil
			}
			break
		}
		if u.Scheme != "unix" || u.Host != "" || !filepath.IsAbs(u.Path) || u.Path == "/" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("unsupported SDK local socket")
		}
		dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, "unix", u.Path)
			if err != nil {
				return nil, err
			}
			tracked := &sdkLocalConn{Conn: conn, owner: t}
			t.mu.Lock()
			if t.closed.Load() {
				t.mu.Unlock()
				conn.Close()
				return nil, fmt.Errorf("SDK transport closed")
			}
			t.localConns[tracked] = struct{}{}
			t.mu.Unlock()
			return tracked, nil
		}
	case "SSH":
		target := u.Hostname()
		if u.User != nil && u.User.Username() != "" {
			target = u.User.Username() + "@" + target
		}
		// Leave multiplexing to the user's trusted OpenSSH configuration.
		args := []string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-T"}
		if u.Port() != "" {
			args = append(args, "-p", u.Port())
		}
		args = append(args, "--", target, quoteRemote("docker", "system", "dial-stdio"))
		dial = func(ctx context.Context, _, _ string) (net.Conn, error) { return t.dialSSH(ctx, args) }
		// The SDK needs a supported logical host; the dialer retains the pinned SSH destination.
		t.host = "http://docker"
	default:
		return nil, fmt.Errorf("unsupported SDK endpoint transport")
	}
	t.transport = &http.Transport{Proxy: nil, MaxIdleConns: 32, MaxIdleConnsPerHost: 16, IdleConnTimeout: 90 * time.Second, DialContext: dial}
	t.httpClient = &http.Client{Transport: t}
	return t, nil
}
func (t *sdkTransport) dialSSH(ctx context.Context, args []string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	processCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(processCtx, "ssh", args...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "SSH_ASKPASS_REQUIRE=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "SSH_ASKPASS_REQUIRE=never")
	configureCapturedProcess(cmd)
	cmd.WaitDelay = 200 * time.Millisecond
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("SSH transport unavailable")
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		in.Close()
		return nil, fmt.Errorf("SSH transport unavailable")
	}
	cmd.Stderr = io.Discard
	t.mu.Lock()
	if t.closed.Load() || ctx.Err() != nil {
		t.mu.Unlock()
		cancel()
		in.Close()
		out.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("SDK transport closed")
	}
	if err = cmd.Start(); err != nil {
		t.mu.Unlock()
		cancel()
		in.Close()
		out.Close()
		return nil, fmt.Errorf("SSH transport unavailable")
	}
	c := &sdkSSHConn{in: in, out: out, cancel: cancel, done: make(chan struct{})}
	t.conns[c] = struct{}{}
	t.mu.Unlock()
	go func() { cmd.Wait(); t.mu.Lock(); delete(t.conns, c); t.mu.Unlock(); close(c.done) }()
	return c, nil
}
func (t *sdkTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.closed.Load() {
		return nil, fmt.Errorf("SDK transport closed")
	}
	if err := t.docker.verify(r.Context()); err != nil {
		return nil, err
	}
	return t.transport.RoundTrip(r)
}
func (t *sdkTransport) Close() error {
	t.closed.Store(true)
	t.transport.CloseIdleConnections()
	t.mu.Lock()
	list := make([]*sdkSSHConn, 0, len(t.conns))
	for c := range t.conns {
		list = append(list, c)
	}
	local := make([]*sdkLocalConn, 0, len(t.localConns))
	for c := range t.localConns {
		local = append(local, c)
	}
	t.mu.Unlock()
	for _, c := range list {
		c.Close()
	}
	for _, c := range local {
		c.Close()
	}
	return nil
}

type sdkLocalConn struct {
	net.Conn
	owner *sdkTransport
	once  sync.Once
}

func (c *sdkLocalConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.Conn.Close()
		c.owner.mu.Lock()
		delete(c.owner.localConns, c)
		c.owner.mu.Unlock()
	})
	return err
}

type sdkSSHConn struct {
	in     io.WriteCloser
	out    io.ReadCloser
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func (c *sdkSSHConn) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *sdkSSHConn) Write(p []byte) (int, error) { return c.in.Write(p) }
func (c *sdkSSHConn) Close() error {
	c.once.Do(func() { c.cancel(); c.in.Close(); c.out.Close(); <-c.done })
	return nil
}

type sdkSSHAddr string

func (a sdkSSHAddr) Network() string       { return "ssh" }
func (a sdkSSHAddr) String() string        { return string(a) }
func (c *sdkSSHConn) LocalAddr() net.Addr  { return sdkSSHAddr("local") }
func (c *sdkSSHConn) RemoteAddr() net.Addr { return sdkSSHAddr("remote") }
func (c *sdkSSHConn) SetDeadline(t time.Time) error {
	if err := c.SetReadDeadline(t); err != nil {
		return err
	}
	return c.SetWriteDeadline(t)
}
func (c *sdkSSHConn) SetReadDeadline(t time.Time) error {
	if p, ok := c.out.(interface{ SetReadDeadline(time.Time) error }); ok {
		return p.SetReadDeadline(t)
	}
	return fmt.Errorf("SSH read deadline unavailable")
}
func (c *sdkSSHConn) SetWriteDeadline(t time.Time) error {
	if p, ok := c.in.(interface{ SetWriteDeadline(time.Time) error }); ok {
		return p.SetWriteDeadline(t)
	}
	return fmt.Errorf("SSH write deadline unavailable")
}
