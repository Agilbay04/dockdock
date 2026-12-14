package docker

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestProcessBoundedInputSubprocess(t *testing.T) {
	if os.Getenv("DOCKDOCK_INPUT_FIXTURE") == "1" {
		b := make([]byte, 64)
		n, _ := os.Stdin.Read(b)
		if string(b[:n]) == "oversize-output" {
			for i := 0; i < 100; i++ {
				os.Stdout.Write([]byte(strings.Repeat("x", 4096)))
			}
		} else {
			os.Stdout.Write(b[:n])
		}
		os.Exit(0)
	}
	p := Process{Path: os.Args[0], Env: append(os.Environ(), "DOCKDOCK_INPUT_FIXTURE=1", "GORACE=atexit_sleep_ms=0"), Limit: 1024, Timeout: 20 * time.Second}
	input, ok := any(p).(remoteInputExecutor)
	if !ok {
		t.Fatal("Process has no bounded stdin transport")
	}
	got, err := input.RunInput(context.Background(), []byte("fixture"), "-test.run=^TestProcessBoundedInputSubprocess$")
	if err != nil || string(got) != "fixture" {
		t.Fatalf("echo %q %v", got, err)
	}
	if _, err = input.RunInput(context.Background(), []byte("oversize-output"), "-test.run=^TestProcessBoundedInputSubprocess$"); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("output limit: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = input.RunInput(ctx, []byte("fixture"), "-test.run=^TestProcessBoundedInputSubprocess$"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel %v", err)
	}
	if _, err = input.RunInput(context.Background(), make([]byte, remoteWireLimit+1), "-test.run=^TestProcessBoundedInputSubprocess$"); err == nil {
		t.Fatal("unbounded input accepted")
	}
}
