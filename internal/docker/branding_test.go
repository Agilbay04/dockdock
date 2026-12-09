package docker

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRegistryUsesOnlyApplicationNamespaceWithoutStartupWrite(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	want := filepath.Join(dir, "dockdock", "projects.json")
	path, err := RegistryPath()
	if err != nil || path != want {
		t.Fatal(path, err)
	}
	if _, err = os.Stat(filepath.Dir(want)); !os.IsNotExist(err) {
		t.Fatal("startup created config")
	}
	other := filepath.Join(dir, "other-application", "projects.json")
	os.MkdirAll(filepath.Dir(other), 0700)
	original := []byte(`{"version":1,"projects":[]}`)
	os.WriteFile(other, original, 0600)
	path, err = RegistryPath()
	if err != nil || path != want {
		t.Fatal("registry namespace must remain dockdock", path, err)
	}
	store := &Registry{Path: path}
	if _, err = store.Read(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(other)
	if !bytes.Equal(original, after) {
		t.Fatal("startup rewrote unrelated registry")
	}
	os.MkdirAll(filepath.Dir(want), 0700)
	os.WriteFile(want, original, 0600)
	path, _ = RegistryPath()
	if path != want {
		t.Fatal("new config precedence", path)
	}
}
