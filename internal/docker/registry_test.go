package docker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposeRegistrationPrivateMetadataSurvivesReload(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := RegistryPath()
	if err != nil {
		t.Fatal(err)
	}
	store := &Registry{Path: path}
	project := ComposeProject{Name: "demo-web", Directory: t.TempDir(), Files: []string{"/example.test/compose.yaml"}, Endpoint: "endpoint", Registered: true}
	if err = store.Register(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	loaded, err := (&Registry{Path: path}).Read()
	if err != nil || len(loaded) != 1 || loaded[0].Name != "demo-web" {
		t.Fatal(loaded, err)
	}
	info, _ := os.Stat(path)
	dir, _ := os.Stat(filepath.Dir(path))
	if info.Mode().Perm() != 0600 || dir.Mode().Perm() != 0700 {
		t.Fatal("config not private", info.Mode(), dir.Mode())
	}
	b, _ := os.ReadFile(path)
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		t.Fatal(string(b))
	}
	if strings.Contains(string(b), "Env") || strings.Contains(string(b), "Command") {
		t.Fatal("non-metadata storage")
	}
	project.Files = []string{"/example.test/new.yaml"}
	if err = store.Register(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Read()
	if err != nil || len(loaded) != 1 || loaded[0].Files[0] != project.Files[0] {
		t.Fatal("registration not stable", loaded, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatal("atomic temp files leaked", entries)
	}
}
