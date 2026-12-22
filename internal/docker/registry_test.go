package docker

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestComposeRegistryLockSerializesIndependentProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Windows registry not covered")
	}
	if path := os.Getenv("DOCKDOCK_TEST_REGISTRY_LOCK"); path != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		p := ComposeProject{Name: "app", Endpoint: "fixture", Directory: filepath.Dir(path), Files: []string{path}}
		err := (&Registry{Path: path}).Register(ctx, p)
		if os.Getenv("DOCKDOCK_TEST_REGISTRY_WAIT") == "yes" {
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("same-path writer did not wait for the transaction: %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	same := filepath.Join(dir, "one.json")
	other := filepath.Join(dir, "two.json")
	unlock, err := (&Registry{Path: same}).lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, tc := range []struct{ path, wait string }{{same, "yes"}, {other, "no"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestComposeRegistryLockSerializesIndependentProcesses$")
		cmd.Env = append(os.Environ(), "DOCKDOCK_TEST_REGISTRY_LOCK="+tc.path, "DOCKDOCK_TEST_REGISTRY_WAIT="+tc.wait, "GORACE=atexit_sleep_ms=0")
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("writer %s: %v: %s", tc.wait, err, out)
		}
	}
	if _, err := os.Stat(same); !os.IsNotExist(err) {
		t.Fatal("cancelled writer published metadata", err)
	}
	if rows, err := (&Registry{Path: other}).Read(); err != nil || len(rows) != 1 {
		t.Fatalf("distinct registry blocked: %+v %v", rows, err)
	}
}

func TestComposeRegistrationPrivateMetadataSurvivesReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "projects.json")
	store := &Registry{Path: path}
	project := ComposeProject{Name: "demo-web", Directory: t.TempDir(), Files: []string{filepath.Join(t.TempDir(), "compose.yaml")}, Endpoint: "endpoint", Registered: true}
	if err := store.Register(context.Background(), project); err != nil {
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
	project.Files = []string{filepath.Join(project.Directory, "new.yaml")}
	if err := store.Register(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Read()
	if err != nil || len(loaded) != 1 || loaded[0].Files[0] != project.Files[0] {
		t.Fatal("registration not stable", loaded, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 2 || entries[0].Name() != "projects.json" || entries[1].Name() != "projects.json.lock" {
		t.Fatal("atomic temp files leaked", entries)
	}
	lock, err := entries[1].Info()
	if err != nil || !lock.Mode().IsRegular() || lock.Mode().Perm() != 0600 {
		t.Fatal("persistent transaction lock is not private", err)
	}
}
