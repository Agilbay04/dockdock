package docker

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCancelledProcessAndMergedLogStreams(t *testing.T) {
	if os.Getenv("DOCKDOCK_STREAM_CHILD") == "1" {
		os.Stdout.WriteString("stdout\n")
		os.Stderr.WriteString("stderr\n")
		os.Exit(0)
	}
	p := Process{Path: os.Args[0], Env: append(os.Environ(), "DOCKDOCK_STREAM_CHILD=1", "GORACE=atexit_sleep_ms=0"), Timeout: 5 * time.Second}
	out, err := p.RunBounded(context.Background(), LogLimit, true, "-test.run=TestCancelledProcessAndMergedLogStreams")
	if err != nil || !strings.Contains(string(out), "stdout") || !strings.Contains(string(out), "stderr") {
		t.Fatal(string(out), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = p.Run(ctx, "-test.run=TestCancelledProcessAndMergedLogStreams"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation", err)
	}
}

func TestChangedContextDefinitionBlocksRequest(t *testing.T) {
	r := &changingRunner{}
	ep, err := ResolveEndpoint(context.Background(), r, "default", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := Docker{Exec: r, Endpoint: ep}
	r.changed = true
	if err = d.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	if r.daemonCalls != 0 {
		t.Fatal("retargeted daemon used")
	}
}

type changingRunner struct {
	changed     bool
	daemonCalls int
}

func (r *changingRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	if len(args) > 1 && args[0] == "context" {
		if r.changed {
			return []byte(`[{"Name":"default","Endpoints":{"docker":{"Host":"tcp://example.test:2375"}}}]`), nil
		}
		return []byte(`[{"Name":"default","Endpoints":{"docker":{"Host":"unix:///example.test/docker.sock"}}}]`), nil
	}
	r.daemonCalls++
	return nil, nil
}

func TestWhitelistAcrossAllResourceDetails(t *testing.T) {
	for _, section := range []Section{Containers, Images, Volumes, Networks} {
		r := &recordingRunner{output: []byte(`{"Name":"demo-web","ID":"abc123","Env":["TOKEN=hidden"],"Labels":{"token":"hidden"},"Options":{"password":"hidden"},"Config":{"Env":["hidden"]}}`)}
		d := Docker{Exec: r, Endpoint: Endpoint{Host: "unix:///example.test"}}
		out, err := d.Detail(context.Background(), Resource{Kind: section, ID: "abc123", Target: "abc123", Name: "demo-web"})
		if err != nil || strings.Contains(out, "hidden") {
			t.Fatal(out, err)
		}
	}
}

func TestErrorURLCredentialsAreRedacted(t *testing.T) {
	got := CleanError("cannot connect to tcp://demo:secret@example.test:2375\x1b[31m\u202e")
	if strings.Contains(got, "secret") || strings.Contains(got, "\x1b") || strings.Contains(got, "\u202e") {
		t.Fatal(got)
	}
}
