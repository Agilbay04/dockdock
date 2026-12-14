//go:build unix

package docker

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestCapturedCancellationKillsOwnedDescendants(t *testing.T) {
	mode := os.Getenv("DOCKDOCK_GROUP_CHILD")
	ready, late := os.Getenv("DOCKDOCK_GROUP_READY"), os.Getenv("DOCKDOCK_GROUP_LATE")
	if mode == "leaf" {
		os.WriteFile(ready, []byte("ready"), 0600)
		time.Sleep(1200 * time.Millisecond)
		os.WriteFile(late, []byte("escaped"), 0600)
		os.Exit(0)
	}
	if mode == "parent" {
		child := exec.Command(os.Args[0], "-test.run=^TestCapturedCancellationKillsOwnedDescendants$")
		child.Env = append(os.Environ(), "DOCKDOCK_GROUP_CHILD=leaf")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if child.Start() != nil {
			os.Exit(2)
		}
		child.Wait()
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	dir := t.TempDir()
	ready = filepath.Join(dir, "ready")
	late = filepath.Join(dir, "late")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := Process{Path: os.Args[0], Timeout: 10 * time.Second, Env: append(os.Environ(), "DOCKDOCK_GROUP_CHILD=parent", "DOCKDOCK_GROUP_READY="+ready, "DOCKDOCK_GROUP_LATE="+late, "GORACE=atexit_sleep_ms=0")}
	done := make(chan error, 1)
	go func() { _, err := p.Run(ctx, "-test.run=^TestCapturedCancellationKillsOwnedDescendants$"); done <- err }()
	deadline := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("helper did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancellation accepted")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation blocked")
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(late); !os.IsNotExist(err) {
		t.Fatal("owned descendant escaped cancellation", err)
	}
}

func TestCapturedProcessNoControllingTTY(t *testing.T) {
	if os.Getenv("DOCKDOCK_SESSION_CHILD") == "1" {
		sid, e := unix.Getsid(0)
		if e != nil {
			os.Exit(2)
		}
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		hasTTY := err == nil
		if hasTTY {
			tty.Close()
		}
		json.NewEncoder(os.Stdout).Encode(map[string]string{"sid": strconv.Itoa(sid), "pid": strconv.Itoa(os.Getpid()), "tty": strconv.FormatBool(hasTTY), "ask": os.Getenv("SSH_ASKPASS_REQUIRE"), "agent": os.Getenv("SSH_AUTH_SOCK")})
		os.Exit(0)
	}
	env := append(os.Environ(), "DOCKDOCK_SESSION_CHILD=1", "SSH_ASKPASS_REQUIRE=force", "SSH_AUTH_SOCK=/owned-test/agent", "GORACE=atexit_sleep_ms=0")
	p := Process{Path: os.Args[0], Env: env, Timeout: 10 * time.Second}
	out, err := p.Run(context.Background(), "-test.run=^TestCapturedProcessNoControllingTTY$")
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]string
	if err = json.Unmarshal(out, &result); err != nil {
		t.Fatal(err)
	}
	if result["sid"] != result["pid"] || result["tty"] != "false" || result["ask"] != "never" || result["agent"] != "/owned-test/agent" {
		t.Fatalf("interactive capture boundary: %v", result)
	}
	if env[len(env)-3] != "SSH_ASKPASS_REQUIRE=force" {
		t.Fatal("caller environment mutated")
	}
}
