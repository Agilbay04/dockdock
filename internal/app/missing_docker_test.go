package app

import (
	"bytes"
	"context"
	"dockdock/internal/docker"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerAbsentHelpVersionAndCheck(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, flag := range []string{"--help", "--version", "--check", "--snapshot=compose"} {
		t.Run(flag, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := RunCLI(context.Background(), []string{flag}, &out, &stderr, false, OpenDocker)
			if flag == "--help" || flag == "--version" {
				if code != 0 || out.Len() == 0 || stderr.Len() != 0 {
					t.Fatalf("%s: %d %s", flag, code, stderr.String())
				}
			} else if code != 1 || !strings.Contains(stderr.String(), "Docker CLI unavailable") {
				t.Fatalf("missing Docker diagnostic: %d %s", code, stderr.String())
			}
		})
	}
	d := docker.Docker{Exec: docker.Process{Path: filepath.Join(t.TempDir(), "not-docker")}, Endpoint: docker.Endpoint{Host: "unix:///fixture"}}
	if err := d.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "Docker CLI unavailable") {
		t.Fatal("missing absolute binary diagnostic", err)
	}
}

type unavailableExecutor struct{ why string }

func (f unavailableExecutor) Run(context.Context, ...string) ([]byte, error) {
	return nil, fmt.Errorf("%s", f.why)
}

func TestDaemonAndComposePluginFailuresAreReadable(t *testing.T) {
	for _, tc := range []struct{ flag, why, want string }{{"--check", "Cannot connect to the Docker daemon", "Cannot connect"}, {"--snapshot=compose", "docker: 'compose' is not a docker command", "Compose plugin"}} {
		t.Run(tc.flag, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := RunCLI(context.Background(), []string{tc.flag}, &out, &stderr, false, func(context.Context, string) (docker.Docker, error) {
				return docker.Docker{Exec: unavailableExecutor{tc.why}, Endpoint: docker.Endpoint{Host: "unix:///fixture"}, Store: &docker.Registry{Path: filepath.Join(t.TempDir(), "projects.json")}}, nil
			})
			if code != 1 || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "panic") {
				t.Fatalf("unfriendly failure %d %s", code, stderr.String())
			}
		})
	}
}
