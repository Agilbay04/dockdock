//go:build linux

package tui

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

type bridgeTestSession struct {
	net.Conn
	sizes chan [2]uint
}

func (s *bridgeTestSession) Resize(_ context.Context, h, w uint) error {
	s.sizes <- [2]uint{h, w}
	return nil
}

func TestSDKExecBridgePTY(t *testing.T) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	master := os.NewFile(uintptr(fd), "master")
	defer master.Close()
	if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	if err = unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	before, err := term.GetState(slave.Fd())
	if err != nil {
		t.Fatal(err)
	}
	local, remote := net.Pipe()
	defer remote.Close()
	session := &bridgeTestSession{Conn: local, sizes: make(chan [2]uint, 8)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	cmd := &sdkExecBridge{ctx: ctx, start: func(_ context.Context, h, w uint) (execBridgeSession, error) {
		close(started)
		if h != 24 || w != 80 {
			t.Errorf("initial size %dx%d", h, w)
		}
		return session, nil
	}}
	cmd.SetStdin(slave)
	cmd.SetStdout(slave)
	cmd.SetStderr(slave)
	done := make(chan error, 1)
	exited := make(chan struct{})
	go func() { defer close(exited); done <- cmd.Run() }()
	defer func() { cancel(); <-exited }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("start blocked")
	}
	received := make(chan string, 1)
	go func() {
		b := make([]byte, 1)
		_, e := io.ReadFull(remote, b)
		if e == nil {
			received <- string(b)
		}
	}()
	if _, err = master.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got != "x" {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("raw input not forwarded")
	}
	output := make(chan string, 1)
	go func() {
		buf := make([]byte, 2)
		if _, e := io.ReadFull(master, buf); e == nil {
			output <- string(buf)
		}
	}()
	if _, err = remote.Write([]byte("OK")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-output:
		if got != "OK" {
			t.Fatalf("output %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("output not forwarded")
	}
	if err = unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 100}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-session.sizes:
		if got != [2]uint{40, 100} {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("resize not forwarded")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel blocked")
	}
	after, err := term.GetState(slave.Fd())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("terminal state not restored")
	}
}
