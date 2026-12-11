package app

import (
	"bytes"
	"context"
	"dockdock/internal/docker"
	"encoding/json"
	"strings"
	"testing"
)

// Snapshot assertions formerly shared a test with terminal shortcut assertions.
func TestSnapshotBranding(t *testing.T) {
	var out struct{ Product, Version string }
	encoded, _ := json.Marshal(Snapshot{Product: "dockdock", Version: Version})
	json.Unmarshal(encoded, &out)
	if out.Product != "dockdock" || out.Version != "1.0.2" {
		t.Fatal(out)
	}
}

func TestCLISafeModesAndNonTerminal(t *testing.T) {
	called := 0
	r := &recordingRunner{output: []byte(`{"ID":"abc123","Names":"demo-web","State":"running"}`)}
	factory := func(_ context.Context, explicit string) (docker.Docker, error) {
		called++
		if explicit != "chosen" && explicit != "" {
			t.Fatal(explicit)
		}
		return docker.Docker{Exec: r, Endpoint: docker.Endpoint{Host: "unix:///example.test"}}, nil
	}
	for _, args := range [][]string{{"--help"}, {"--version"}, {}} {
		var out, err bytes.Buffer
		code := RunCLI(context.Background(), args, &out, &err, false, factory)
		if len(args) == 0 {
			if code == 0 || !strings.Contains(err.String(), "terminal") {
				t.Fatal("missing terminal diagnostic", code, err.String())
			}
		} else if code != 0 || out.Len() == 0 {
			t.Fatal(args, code, err.String())
		}
	}
	if called != 0 {
		t.Fatal("help/version/nonTTY accessed daemon")
	}
	var out, err bytes.Buffer
	if code := RunCLI(context.Background(), []string{"--context", "chosen", "--snapshot", "containers"}, &out, &err, false, factory); code != 0 {
		t.Fatal(code, err.String())
	}
	var snap Snapshot
	if e := json.Unmarshal(out.Bytes(), &snap); e != nil || len(snap.Resources) != 1 || snap.Resources[0].Name != "demo-web" {
		t.Fatal(out.String(), e)
	}
	out.Reset()
	err.Reset()
	if code := RunCLI(context.Background(), []string{"--check"}, &out, &err, false, factory); code != 0 || !strings.Contains(out.String(), "ready") {
		t.Fatal(code, out.String(), err.String())
	}
	for _, args := range [][]string{{"--snapshot", "unknown"}, {"--check", "--snapshot"}, {"--unknown"}, {"extra"}} {
		out.Reset()
		err.Reset()
		if RunCLI(context.Background(), args, &out, &err, false, factory) == 0 {
			t.Fatal("bad options accepted", args)
		}
	}
	for _, call := range r.calls {
		for _, arg := range call {
			if arg == "rm" || arg == "start" {
				t.Fatal("safe CLI mutated")
			}
		}
	}
}
