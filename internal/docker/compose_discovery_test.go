package docker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type composeRunner struct {
	calls   [][]string
	compose string
	labels  string
}

func (r *composeRunner) Run(_ context.Context, a ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, a...))
	for _, arg := range a {
		if arg == "compose" {
			return []byte(r.compose), nil
		}
		if arg == "container" {
			return []byte(r.labels), nil
		}
	}
	return nil, nil
}

func TestComposeDiscoveryMergesExplicitDownProjectsAndLabelPaths(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	os.WriteFile(file, []byte("services: {}\n"), 0600)
	ep := Endpoint{Host: "unix:///example.test"}
	path := filepath.Join(t.TempDir(), "private", "projects.json")
	store := &Registry{Path: path}
	if err := store.Register(context.Background(), ComposeProject{Name: "demo-web", Directory: dir, Files: []string{file}, Endpoint: ep.Identity(), Registered: true}); err != nil {
		t.Fatal(err)
	}
	runner := &composeRunner{compose: `[{"Name":"sample-worker","Status":"running(1)","ConfigFiles":"/example.test/remote/compose.yaml"}]`, labels: `{"Project":"sample-worker","Directory":"/example.test/remote","Files":"/example.test/remote/compose.yaml"}`}
	d := Docker{Exec: runner, Endpoint: ep, Store: store}
	rows, err := d.List(context.Background(), Compose)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	if rows[0].Name != "demo-web" || rows[0].Project == nil || !rows[0].Project.Registered || rows[0].State != "registered" {
		t.Fatal("Down registration disappeared", rows)
	}
	if !strings.Contains(rows[1].Summary, "unavailable locally") {
		t.Fatal("remote label path treated as available", rows[1])
	}
	if len(runner.calls) != 2 {
		t.Fatal("Compose + whitelisted labels not queried", runner.calls)
	}
	for _, a := range runner.calls {
		if strings.Contains(strings.Join(a, " "), "{{json .Labels}}") {
			t.Fatal("secret label dump")
		}
	}
}
