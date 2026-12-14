package app

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"dockdock/internal/docker"
)

func TestRefreshIntervalHelpWithoutDocker(t *testing.T) {
	var out, stderr bytes.Buffer
	called := false
	factory := func(context.Context, string) (docker.Docker, error) { called = true; return docker.Docker{}, nil }
	code := RunCLI(context.Background(), []string{"--refresh-interval", "0", "--help"}, &out, &stderr, false, factory)
	if code != 0 || called || !strings.Contains(out.String(), "refresh-interval") {
		t.Fatalf("code=%d docker=%v out=%q err=%q", code, called, out.String(), stderr.String())
	}
}

func TestInvalidRefreshIntervalRejectedBeforeDocker(t *testing.T) {
	for _, value := range []string{"-1s", "500ms", "nonsense"} {
		t.Run(value, func(t *testing.T) {
			var out, stderr bytes.Buffer
			called := false
			factory := func(context.Context, string) (docker.Docker, error) { called = true; return docker.Docker{}, nil }
			code := RunCLI(context.Background(), []string{"--refresh-interval=" + value, "--check"}, &out, &stderr, false, factory)
			if code != 2 || called || !strings.Contains(stderr.String(), "refresh-interval") {
				t.Fatalf("code=%d docker=%v err=%q", code, called, stderr.String())
			}
		})
	}
}

func TestValidRefreshIntervalDoesNotChangeSnapshotOutput(t *testing.T) {
	for _, value := range []string{"0", "1s", "10s", "1m"} {
		t.Run(value, func(t *testing.T) {
			var out, stderr bytes.Buffer
			r := &recordingRunner{output: []byte(`{"Name":"example-volume","Driver":"local"}`)}
			factory := func(context.Context, string) (docker.Docker, error) {
				return docker.Docker{Exec: r, Endpoint: docker.Endpoint{Host: "unix:///example.test"}}, nil
			}
			code := RunCLI(context.Background(), []string{"--refresh-interval=" + value, "--snapshot=volumes"}, &out, &stderr, false, factory)
			if code != 0 || !strings.Contains(out.String(), `"product": "dockdock"`) {
				t.Fatalf("code=%d out=%q err=%q", code, out.String(), stderr.String())
			}
		})
	}
}
