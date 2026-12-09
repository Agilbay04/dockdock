package docker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestComposeOperationMatrixAndDownToUpPersistence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ep := Endpoint{Host: "unix:///example.test"}
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	os.WriteFile(file, []byte("services: {}\n"), 0600)
	files, _ := json.Marshal([]string{file})
	path, _ := RegistryPath()
	store := &Registry{Path: path}
	runner := &recordingRunner{}
	d := Docker{Exec: runner, Endpoint: ep, Store: store}
	registration, err := d.Prepare(context.Background(), Draft{Kind: "compose.register", Values: map[string]string{"name": "demo-web", "directory": dir, "files": string(files)}, Endpoint: ep.Identity()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Execute(context.Background(), registration); err != nil {
		t.Fatal(err)
	}
	registered, _ := store.Read()
	p := registered[0]
	r := Resource{Kind: Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}
	base := []string{"compose", "--project-directory", dir, "-p", "demo-web", "-f", file}
	for _, tc := range []struct {
		kind                               string
		v                                  map[string]string
		tail                               []string
		destructive, readOnly, interactive bool
	}{{"compose.up", nil, []string{"up", "--detach", "--no-build", "--pull", "never"}, false, false, false}, {"compose.down", nil, []string{"down", "--timeout", "10"}, true, false, false}, {"compose.start", nil, []string{"start"}, false, false, false}, {"compose.stop", nil, []string{"stop", "--timeout", "10"}, false, false, false}, {"compose.restart", nil, []string{"restart", "--timeout", "10"}, false, false, false}, {"compose.pull", nil, []string{"pull"}, false, false, false}, {"compose.build", nil, []string{"--progress", "plain", "build"}, false, false, false}, {"compose.ps", nil, []string{"ps", "--all", "--format", "json"}, false, true, false}, {"compose.logs", nil, []string{"logs", "--no-color", "--tail", "200", "--timestamps"}, false, true, false}, {"compose.exec", map[string]string{"service": "demo-web", "argv": `["sh"]`, "user": "1000", "workdir": "/app"}, []string{"exec", "--user", "1000", "--workdir", "/app", "--", "demo-web", "sh"}, false, false, true}} {
		t.Run(tc.kind, func(t *testing.T) {
			o, err := d.Prepare(context.Background(), Draft{Kind: tc.kind, Resource: r, Values: tc.v, Endpoint: ep.Identity()})
			if err != nil {
				t.Fatal(err)
			}
			want := append(append([]string{}, base...), tc.tail...)
			if !reflect.DeepEqual(o.Args, want) {
				t.Fatalf("%q != %q", o.Args, want)
			}
			if o.Destructive != tc.destructive || o.ReadOnly != tc.readOnly || o.Interactive != tc.interactive {
				t.Fatal("wrong operation semantics", o)
			}
			if tc.kind == "compose.down" {
				if o.ConfirmName != "demo-web" {
					t.Fatal("Down not exact-name")
				}
				if _, err = d.Execute(context.Background(), o); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	projects, _ := (&Registry{Path: path}).Read()
	if len(projects) != 1 {
		t.Fatal("Down removed registration")
	}
	for _, call := range runner.calls {
		for _, arg := range call {
			if arg == "--volumes" || arg == "--rmi" || arg == "--remove-orphans" {
				t.Fatal("unsafe default Down", call)
			}
		}
	}
	os.WriteFile(file, []byte("services: {changed: {}}\n"), 0600)
	if _, err = d.Execute(context.Background(), registration); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("changed Compose source accepted", err)
	}
}
