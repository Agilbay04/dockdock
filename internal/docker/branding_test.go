package docker

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRegistryUsesOnlyApplicationNamespaceWithoutStartupWrite(t *testing.T) {
	root := isolateUserConfig(t)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if relative, err := filepath.Rel(root, dir); err != nil || !filepath.IsLocal(relative) {
		t.Fatalf("refusing config outside disposable fixture: %q (%v)", dir, err)
	}
	want := filepath.Join(dir, "dockdock", "projects.json")
	path, err := RegistryPath()
	if err != nil || path != want {
		t.Fatal(path, err)
	}
	if _, err = os.Stat(filepath.Dir(want)); !os.IsNotExist(err) {
		t.Fatal("startup created config")
	}
	other := filepath.Join(dir, "other-application", "projects.json")
	if err := os.MkdirAll(filepath.Dir(other), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"version":1,"projects":[]}`)
	if err := os.WriteFile(other, original, 0600); err != nil {
		t.Fatal(err)
	}
	path, err = RegistryPath()
	if err != nil || path != want {
		t.Fatal("registry namespace must remain dockdock", path, err)
	}
	store := &Registry{Path: path}
	if _, err = store.Read(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(want)); !os.IsNotExist(err) {
		t.Fatal("reading absent registry created config", err)
	}
	after, err := os.ReadFile(other)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, after) {
		t.Fatal("startup rewrote unrelated registry")
	}
	if err := os.MkdirAll(filepath.Dir(want), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, original, 0600); err != nil {
		t.Fatal(err)
	}
	path, err = RegistryPath()
	if err != nil || path != want {
		t.Fatal("new config precedence", path)
	}
}
