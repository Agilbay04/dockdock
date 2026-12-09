package docker

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestProcessBoundary(t *testing.T) {
	if os.Getenv("DOCKDOCK_TEST_CHILD") == "1" {
		args := os.Args
		mode := args[len(args)-1]
		switch mode {
		case "large":
			os.Stdout.WriteString(strings.Repeat("x", 1024))
		case "sleep":
			time.Sleep(time.Second)
		case "fail":
			os.Stderr.WriteString("permission denied\x1b[31m")
			os.Exit(1)
		default:
			os.Stdout.WriteString(mode)
		}
		os.Exit(0)
	}
	p := Process{Path: os.Args[0], Env: append(os.Environ(), "DOCKDOCK_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0"), Limit: 128, Timeout: 5 * time.Second}
	out, err := p.Run(context.Background(), "-test.run=TestProcessBoundary", "--", "$(touch example.test);demo-web")
	if err != nil || string(out) != "$(touch example.test);demo-web" {
		t.Fatalf("argv changed: %s %v", out, err)
	}
	_, err = p.Run(context.Background(), "-test.run=TestProcessBoundary", "--", "large")
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("limit: %v", err)
	}
	p.Timeout = 100 * time.Millisecond
	_, err = p.Run(context.Background(), "-test.run=TestProcessBoundary", "--", "sleep")
	p.Timeout = 5 * time.Second
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
	_, err = p.Run(context.Background(), "-test.run=TestProcessBoundary", "--", "fail")
	if err == nil || !strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), "\x1b") {
		t.Fatalf("error: %v", err)
	}
	p.Path = "/example.test/missing-docker"
	_, err = p.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Docker CLI") {
		t.Fatalf("missing: %v", err)
	}
}
