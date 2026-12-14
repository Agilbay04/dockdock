package docker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The remembered last server is minimal: name + definition identity only. The
// store is a private bounded file with strict schema; unknown or corrupt
// content is ignored gracefully (readers report "no state").
func TestLastStoreRoundTripStrictSchemaAndBounds(t *testing.T) {
	dir := privateLastFixtureDir(t)
	s := &LastStore{Path: filepath.Join(dir, "last-connection.json")}
	if got, ok := s.Read(); ok || got != (LastConnection{}) {
		t.Fatal("missing state reported", got, ok)
	}
	want := LastConnection{Name: "lab", Identity: "fingerprint-one"}
	if err := s.Write(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Read()
	if !ok || got != want {
		t.Fatal("round trip", got, ok)
	}
	// Existing-context naming rules apply ('+' is a legitimate context name).
	if err := s.Write(context.Background(), LastConnection{Name: "qa+plus", Identity: "fingerprint-plus"}); err != nil {
		t.Fatal(err)
	}
	if got, ok = s.Read(); !ok || got.Name != "qa+plus" {
		t.Fatal("plus-name state", got, ok)
	}
	info, err := os.Lstat(s.Path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		t.Fatal("state file not private regular", info.Mode(), err)
	}
	if err = s.Write(context.Background(), LastConnection{Name: "other", Identity: "fingerprint-two"}); err != nil {
		t.Fatal(err)
	}
	if got, ok = s.Read(); !ok || got.Name != "other" {
		t.Fatal("rewrite", got, ok)
	}
	if err = s.Clear(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok = s.Read(); ok {
		t.Fatal("cleared state still reported")
	}
	// Canceled writes never leave partial state behind.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = s.Write(ctx, want); err == nil {
		t.Fatal("canceled write accepted")
	}
	if _, ok = s.Read(); ok {
		t.Fatal("canceled write persisted")
	}
}

func TestLastStoreIgnoresCorruptUnknownOrOversizedContent(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{"garbage", "{not json"},
		{"empty", ""},
		{"unknown-field", `{"version":1,"name":"lab","identity":"id","extra":"x"}`},
		{"trailing", `{"version":1,"name":"lab","identity":"id"} {"x":1}`},
		{"future-version", `{"version":2,"name":"lab","identity":"id"}`},
		{"default-name", `{"version":1,"name":"default","identity":"id"}`},
		{"unsafe-name", `{"version":1,"name":"-bad","identity":"id"}`},
		{"control-name", "{\"version\":1,\"name\":\"la\\nb\",\"identity\":\"id\"}"},
		{"empty-identity", `{"version":1,"name":"lab","identity":""}`},
		{"long-identity", `{"version":1,"name":"lab","identity":"` + strings.Repeat("a", 300) + `"}`},
		{"missing-fields", `{"version":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &LastStore{Path: filepath.Join(privateLastFixtureDir(t), "last-connection.json")}
			if err := os.WriteFile(s.Path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if got, ok := s.Read(); ok {
				t.Fatalf("unsafe state accepted: %+v", got)
			}
		})
	}
	s := &LastStore{Path: filepath.Join(privateLastFixtureDir(t), "last-connection.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":1,"name":"lab","identity":"id"}`+strings.Repeat(" ", 9000)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Read(); ok {
		t.Fatal("oversized state accepted")
	}
	// Non-private state is refused rather than trusted.
	s = &LastStore{Path: filepath.Join(privateLastFixtureDir(t), "last-connection.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":1,"name":"lab","identity":"id"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Read(); ok {
		t.Fatal("public state file accepted")
	}
}

// The Docker wrapper persists the memory only for SSH connections and clears
// it for Local (switching back to Local must not prompt next start); the state
// file lives beside the configured Registry state.
func TestDockerRememberConnectionPersistsSSHAndClearsLocal(t *testing.T) {
	dir := privateLastFixtureDir(t)
	d := Docker{Store: &Registry{Path: filepath.Join(dir, "projects.json")}}
	ssh := Connection{Name: "lab", Kind: "SSH", Address: "ssh://lab.example.test", Identity: "fingerprint-lab"}
	if err := d.RememberConnection(context.Background(), ssh); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "last-connection.json")); err != nil {
		t.Fatal("state not beside registry state", err)
	}
	got, ok := d.LastConnection()
	if !ok || got != (LastConnection{Name: "lab", Identity: "fingerprint-lab"}) {
		t.Fatal("remembered", got, ok)
	}
	// Test-like or invalid captures never persist.
	if err := d.RememberConnection(context.Background(), Connection{Name: "lab", Kind: "SSH", Identity: ""}); err != nil {
		t.Fatal(err)
	}
	if _, ok = d.LastConnection(); ok {
		t.Fatal("empty identity persisted")
	}
	if err := d.RememberConnection(context.Background(), ssh); err != nil {
		t.Fatal(err)
	}
	// Switching back to Local clears the memory.
	local := Connection{Name: "default", Kind: "Local", Address: "unix:///var/run/docker.sock", Identity: "fingerprint-local"}
	if err := d.RememberConnection(context.Background(), local); err != nil {
		t.Fatal(err)
	}
	if _, ok = d.LastConnection(); ok {
		t.Fatal("Local session kept last-server memory")
	}
	if err := d.RememberConnection(context.Background(), ssh); err != nil {
		t.Fatal(err)
	}
	if err := d.ForgetLastConnection(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok = d.LastConnection(); ok {
		t.Fatal("stale memory not dropped")
	}
}

func TestLastStorePathSitsBesideRegistryState(t *testing.T) {
	path, err := LastStorePath()
	if err != nil {
		t.Fatal(err)
	}
	registry, err := RegistryPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != filepath.Dir(registry) || filepath.Base(path) == filepath.Base(registry) || filepath.Base(path) == "" {
		t.Fatal("state file not beside registry state", path, registry)
	}
}
func TestLastStoreDoesNotRepairExistingDirectoryPermissions(t *testing.T) {
	dir := filepath.Join(privateLastFixtureDir(t), "existing")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	s := &LastStore{Path: filepath.Join(dir, "last-connection.json")}
	if err := s.Write(context.Background(), LastConnection{Name: "lab", Identity: "id"}); err == nil {
		t.Fatal("accepted nonprivate state directory")
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatal("modified existing user directory permissions", info, err)
	}
}

func TestLastStoreCanceledClearPreservesState(t *testing.T) {
	s := &LastStore{Path: filepath.Join(privateLastFixtureDir(t), "last-connection.json")}
	want := LastConnection{Name: "lab", Identity: "id"}
	if err := s.Write(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Clear(ctx); err == nil {
		t.Fatal("canceled history clear succeeded")
	}
	if got, ok := s.Read(); !ok || got != want {
		t.Fatal("canceled clear destroyed remembered state")
	}
}

func TestLastStoreRejectsSymlinkDirectory(t *testing.T) {
	dir := privateLastFixtureDir(t)
	s := &LastStore{Path: filepath.Join(dir, "last-connection.json")}
	if err := s.Write(context.Background(), LastConnection{Name: "lab", Identity: "id"}); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(privateLastFixtureDir(t), "redirect")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	s.Path = filepath.Join(link, "last-connection.json")
	if _, ok := s.Read(); ok {
		t.Fatal("remembered state trusted through symlink directory")
	}
}
func privateLastFixtureDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}
