package docker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func discoveredFixture(t *testing.T) (Docker, ComposeProject, *composeRunner) {
	t.Helper()
	d, p := editorFixture(t)
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "projects.json")}
	p.Registered = false
	b, _ := json.Marshal([]map[string]string{{"Name": p.Name, "Status": "running(1)", "ConfigFiles": strings.Join(p.Files, ",")}})
	runner := &composeRunner{compose: string(b)}
	d.Exec = runner
	return d, p, runner
}

func TestAttachRejectsSymlinkDirectoryBeforeSourceRead(t *testing.T) {
	d, p, _ := discoveredFixture(t)
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0600)
	files, _ := json.Marshal([]string{filepath.Join(link, "compose.yaml")})
	r := Resource{Kind: Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}
	_, err := d.Prepare(context.Background(), Draft{Kind: "compose.attach", Resource: r, Endpoint: d.Endpoint.Identity(), Values: map[string]string{"directory": dir, "files": string(files)}})
	if err == nil {
		t.Fatal("attachment accepted an absolute source through symlink directory")
	}
}

func TestAttachRechecksSymlinkAndDiscoveredProjectAtApproval(t *testing.T) {
	for _, mode := range []string{"symlink", "disappeared", "order"} {
		t.Run(mode, func(t *testing.T) {
			d, p, runner := discoveredFixture(t)
			dir := filepath.Join(t.TempDir(), "source")
			os.Mkdir(dir, 0700)
			path := filepath.Join(dir, "compose.yaml")
			os.WriteFile(path, []byte("services: {}\n"), 0600)
			files, _ := json.Marshal([]string{path})
			r := Resource{Kind: Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}
			ctx := context.Background()
			o, err := d.Prepare(ctx, Draft{Kind: "compose.attach", Resource: r, Endpoint: d.Endpoint.Identity(), Values: map[string]string{"directory": dir, "files": string(files)}})
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "symlink":
				os.Rename(dir, dir+"-moved")
				if err := os.Symlink(dir+"-moved", dir); err != nil {
					t.Skip(err)
				}
			case "disappeared":
				runner.compose = "[]"
			case "order":
				b, _ := json.Marshal([]map[string]string{{"Name": p.Name, "ConfigFiles": path + "," + p.Files[0]}})
				runner.compose = string(b)
			}
			if _, err = d.Execute(ctx, o); err == nil {
				t.Fatal("stale attachment approval accepted", mode)
			}
			stored, _ := d.Store.Read()
			if len(stored) != 0 {
				t.Fatal("rejected attach persisted metadata")
			}
		})
	}
}

func TestPrivateSourceAssociationStillPinsContextDefinition(t *testing.T) {
	d, p := editorFixture(t)
	d.Endpoint.Context = "fixture"
	p.Endpoint = d.Endpoint.Identity()
	d.Store.Register(context.Background(), p)
	d.Exec = &recordingRunner{output: []byte("changed context definition")}
	if _, err := d.OpenComposeFile(context.Background(), p, 0); err == nil {
		t.Fatal("private source binding bypassed changed context definition")
	}
}
