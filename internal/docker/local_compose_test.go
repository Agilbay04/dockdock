package docker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenCreatedComposeDirectoryRejectsReplacedDirectory(t *testing.T) {
	parent := t.TempDir()
	root, err := os.OpenRoot(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	root.Mkdir("new", 0700)
	owned, err := root.Lstat("new")
	if err != nil {
		t.Fatal(err)
	}
	os.Rename(filepath.Join(parent, "new"), filepath.Join(parent, "moved"))
	if err = os.Symlink("moved", filepath.Join(parent, "new")); err != nil {
		t.Skip(err)
	}
	if dir, err := openCreatedComposeDirectory(root, "new", owned); err == nil {
		dir.Close()
		t.Fatal("created directory symlink replacement accepted")
	}
	info, err := os.Lstat(filepath.Join(parent, "new"))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("unowned replacement touched")
	}
}

type createDuplicateRunner struct {
	composeRunner
	path string
}

func (r *createDuplicateRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	for _, arg := range args {
		if arg == "compose" {
			if _, err := os.Stat(filepath.Join(r.path, "compose.yaml")); err == nil {
				return []byte(`[{"Name":"late-demo","ConfigFiles":"/remote/compose.yaml"}]`), nil
			}
		}
	}
	return r.composeRunner.Run(ctx, args...)
}
func TestCreateRechecksLateDuplicateBeforePublishingMetadata(t *testing.T) {
	d, _ := editorFixture(t)
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "projects.json")}
	path := filepath.Join(t.TempDir(), "new")
	d.Exec = &createDuplicateRunner{composeRunner: composeRunner{compose: "[]"}, path: path}
	ctx := context.Background()
	o, err := d.Prepare(ctx, Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "late-demo", "directory": path}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := d.CreateComposeDraft(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.SaveComposeFile(ctx, *doc, "services: {}\n"); err == nil {
		t.Fatal("late duplicate published")
	}
	rows, _ := d.Store.Read()
	if len(rows) != 0 {
		t.Fatal("late duplicate registry entry")
	}
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("late duplicate orphan")
	}
}

type createSwapRunner struct {
	composeRunner
	path    string
	swapped bool
}

func (r *createSwapRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "context" {
		if _, err := os.Stat(filepath.Join(r.path, "compose.yaml")); err == nil && !r.swapped {
			r.swapped = true
			if err = os.Rename(r.path, r.path+"-moved"); err != nil {
				return nil, err
			}
			if err = os.Symlink(r.path+"-moved", r.path); err != nil {
				return nil, err
			}
		}
		return []byte("fixture-context"), nil
	}
	return r.composeRunner.Run(ctx, args...)
}
func TestCreateSaveRejectsDirectorySwapBeforeMetadataPublication(t *testing.T) {
	d, _ := editorFixture(t)
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "private", "projects.json")}
	path := filepath.Join(t.TempDir(), "new")
	runner := &createSwapRunner{composeRunner: composeRunner{compose: "[]"}, path: path}
	d.Exec = runner
	d.Endpoint.Context = "fixture"
	d.Endpoint.fingerprint = sha256.Sum256([]byte("fixture-context"))
	ctx := context.Background()
	o, err := d.Prepare(ctx, Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "swapped-demo", "directory": path}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := d.CreateComposeDraft(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.SaveComposeFile(ctx, *doc, "services: {}\n"); err == nil || !strings.Contains(err.Error(), "partial Create") {
		t.Fatal("swapped Save must disclose retained moved directory", err)
	}
	if !runner.swapped {
		t.Fatal("fixture failed to swap during Save")
	}
	rows, err := d.Store.Read()
	if err != nil || len(rows) != 0 {
		t.Fatal("swapped directory published metadata", err)
	}
}

func TestCreateSaveRollsBackAfterRegistryIOFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission failure fixture requires unprivileged user")
	}
	d, _ := editorFixture(t)
	d.Exec = &composeRunner{compose: "[]"}
	storeParent := t.TempDir()
	d.Store = &Registry{Path: filepath.Join(storeParent, "private", "projects.json")}
	path := filepath.Join(t.TempDir(), "new")
	ctx := context.Background()
	o, err := d.Prepare(ctx, Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "io-demo", "directory": path}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := d.CreateComposeDraft(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(storeParent, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(storeParent, 0700)
	if _, err = d.SaveComposeFile(ctx, *doc, "services: {}\n"); err == nil {
		t.Fatal("registry IO failure was ignored")
	}
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("IO failure left owned file/directory")
	}
	if _, err = os.Lstat(d.Store.Path); !os.IsNotExist(err) {
		t.Fatal("IO failure published registry")
	}
}

func TestCreateSaveRollsBackOwnedFilesOnRegistryCapacityFailure(t *testing.T) {
	d, p := editorFixture(t)
	d.Exec = &composeRunner{compose: "[]"}
	entries := make([]ComposeProject, 256)
	for i := range entries {
		entries[i] = p
		entries[i].Name = fmt.Sprintf("existing-%03d", i)
	}
	b, _ := json.Marshal(registryDocument{Version: 1, Projects: entries})
	if err := os.WriteFile(d.Store.Path, b, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "new-project")
	ctx := context.Background()
	o, err := d.Prepare(ctx, Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "capacity-demo", "directory": path}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := d.CreateComposeDraft(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.SaveComposeFile(ctx, *doc, "services: {}\n"); err == nil || !strings.Contains(err.Error(), "256") {
		t.Fatal("expected post-file registry failure", err)
	}
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("failed Save left orphan directory/file", err)
	}
	after, _ := os.ReadFile(d.Store.Path)
	if string(after) != string(b) {
		t.Fatal("failed Save modified registry")
	}
}

func TestCreateRejectsStaleApprovalAndSave(t *testing.T) {
	for _, mode := range []string{"target", "parent-symlink", "parent-replaced", "endpoint", "duplicate", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			d, _ := editorFixture(t)
			d.Store = &Registry{Path: filepath.Join(t.TempDir(), "private", "projects.json")}
			runner := &composeRunner{compose: "[]"}
			d.Exec = runner
			parent := filepath.Join(t.TempDir(), "parent")
			os.Mkdir(parent, 0700)
			path := filepath.Join(parent, "new")
			ctx := context.Background()
			o, err := d.Prepare(ctx, Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "new-demo", "directory": path}})
			if err != nil {
				t.Fatal(err)
			}
			doc, err := d.CreateComposeDraft(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "target":
				os.Mkdir(path, 0700)
				os.WriteFile(filepath.Join(path, "keep"), []byte("owned by someone else"), 0600)
			case "parent-symlink":
				os.Rename(parent, parent+"-moved")
				if err = os.Symlink(parent+"-moved", parent); err != nil {
					t.Skip(err)
				}
			case "parent-replaced":
				os.Rename(parent, parent+"-moved")
				os.Mkdir(parent, 0700)
			case "endpoint":
				d.Endpoint.Host = "unix:///changed.test"
			case "duplicate":
				runner.compose = `[{"Name":"new-demo","ConfigFiles":"/remote/compose.yaml"}]`
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if _, err = d.SaveComposeFile(ctx, *doc, "services: {}\n"); err == nil {
				t.Fatal("stale draft saved", mode)
			}
			if rows, _ := d.Store.Read(); len(rows) != 0 {
				t.Fatal("failed Save persisted metadata")
			}
			if mode == "target" {
				if b, _ := os.ReadFile(filepath.Join(path, "keep")); string(b) != "owned by someone else" {
					t.Fatal("unowned file removed")
				}
			}
		})
	}
}

func TestCreateOperationCannotFallThroughToDockerExecution(t *testing.T) {
	d, _ := editorFixture(t)
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "projects.json")}
	runner := &composeRunner{compose: "[]"}
	d.Exec = runner
	o, err := d.Prepare(context.Background(), Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "draft-demo", "directory": filepath.Join(t.TempDir(), "new")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Execute(context.Background(), o); err == nil {
		t.Fatal("Create must use editor draft API, never invoke Docker with empty argv")
	}
}

func TestLocalAttachRechecksDirectoryEvenWhenFilesOutsideIt(t *testing.T) {
	d, p := editorFixture(t)
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "projects.json")}
	d.Exec = &composeRunner{compose: "[]"}
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "directory")
	os.Mkdir(dir, 0700)
	files := `["` + p.Files[0] + `"]`
	o, err := d.Prepare(ctx, Draft{Kind: "compose.local.attach", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "linked-demo", "directory": dir, "files": files}})
	if err != nil {
		t.Fatal(err)
	}
	os.Rename(dir, dir+"-moved")
	if err = os.Symlink(dir+"-moved", dir); err != nil {
		t.Skip(err)
	}
	if _, err = d.Execute(ctx, o); err == nil {
		t.Fatal("approval accepted symlink project directory")
	}
}

func TestCreateComposeDraftWritesOnlyOnExplicitSave(t *testing.T) {
	d, _ := editorFixture(t)
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "private", "projects.json")}
	d.Exec = &composeRunner{compose: "[]"}
	path := filepath.Join(t.TempDir(), "new-project")
	ctx := context.Background()
	o, err := d.Prepare(ctx, Draft{Kind: "compose.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "new-demo", "directory": path}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := d.CreateComposeDraft(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if !doc.New || doc.Text != "services: {}\n" {
		t.Fatalf("unsafe or non-draft document: %+v", doc)
	}
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("Create wrote before Save")
	}
	if rows, _ := d.Store.Read(); len(rows) != 0 {
		t.Fatal("Create registered before Save")
	}
	saved, err := d.SaveComposeFile(ctx, *doc, "services: {}\n")
	if err != nil {
		t.Fatal(err)
	}
	if saved.New || !saved.Project.Registered {
		t.Fatal("saved draft did not acquire explicit source authority")
	}
	b, err := os.ReadFile(filepath.Join(path, "compose.yaml"))
	if err != nil || string(b) != "services: {}\n" {
		t.Fatal("Save bytes", err)
	}
	if _, err = d.OpenComposeFile(ctx, saved.Project, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = d.SaveComposeFile(ctx, *doc, "services: {}\n"); err == nil {
		t.Fatal("replayed draft overwrote existing directory")
	}
}

func TestLocalAttachPersistsExplicitSourceWithoutDiscovery(t *testing.T) {
	d, p := editorFixture(t)
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "private", "projects.json")}
	d.Exec = &composeRunner{compose: "[]"}
	ctx := context.Background()
	o, err := d.Prepare(ctx, Draft{Kind: "compose.local.attach", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "local-demo", "directory": p.Directory, "files": `["compose.yaml"]`}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Execute(ctx, o); err != nil {
		t.Fatal(err)
	}
	rows, err := d.List(ctx, Compose)
	if err != nil || len(rows) != 1 || !rows[0].Project.Registered {
		t.Fatalf("local project not listed: %v %v", rows, err)
	}
	if _, err = d.OpenComposeFile(ctx, *rows[0].Project, 0); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(d.Store.Path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("registry privacy")
	}
	if _, err = d.Prepare(ctx, o.Draft); err == nil {
		t.Fatal("duplicate association accepted")
	}
}
