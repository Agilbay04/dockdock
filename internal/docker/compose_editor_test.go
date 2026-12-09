package docker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func editorFixture(t *testing.T) (Docker, ComposeProject) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(path, []byte("services:\n  web:\n    image: example:test\n"), 0640); err != nil {
		t.Fatal(err)
	}
	d := Docker{Endpoint: Endpoint{Host: "unix:///example.test"}, Store: &Registry{Path: filepath.Join(dir, "projects.json")}}
	p := ComposeProject{Name: "demo", Directory: dir, Files: []string{path}, Endpoint: d.Endpoint.Identity(), Registered: true}
	if err := d.Store.Register(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return d, p
}

func TestComposeEditorAtomicSaveNoopAndPermissions(t *testing.T) {
	d, p := editorFixture(t)
	ctx := context.Background()
	doc, err := d.OpenComposeFile(ctx, p, 0)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(p.Files[0])
	same, err := d.SaveComposeFile(ctx, *doc, doc.Text)
	after, _ := os.Stat(p.Files[0])
	if err != nil || !os.SameFile(before, after) || same.Text != doc.Text {
		t.Fatal("no-op rewrote", err)
	}
	text := "services:\n  café:\n    image: example:新\n"
	saved, err := d.SaveComposeFile(ctx, *doc, text)
	if err != nil || saved.Text != text {
		t.Fatal(saved, err)
	}
	after, _ = os.Stat(p.Files[0])
	b, _ := os.ReadFile(p.Files[0])
	if after.Mode().Perm() != 0640 || string(b) != text || os.SameFile(before, after) {
		t.Fatal("not atomic/permission preserving")
	}
}

func TestComposeEditorRejectsUnregisteredAndConflict(t *testing.T) {
	for _, mode := range []string{"unregistered", "changed", "replaced", "symlink", "missing", "bad-yaml", "invalid-utf8", "oversized"} {
		t.Run(mode, func(t *testing.T) {
			d, p := editorFixture(t)
			ctx := context.Background()
			doc, err := d.OpenComposeFile(ctx, p, 0)
			if err != nil {
				t.Fatal(err)
			}
			text := "services: {}\n"
			switch mode {
			case "unregistered":
				p.Registered = false
				if _, err = d.OpenComposeFile(ctx, p, 0); err == nil {
					t.Fatal("unregistered label read")
				}
				return
			case "changed":
				os.WriteFile(p.Files[0], []byte("services: {changed: {}}\n"), 0640)
			case "replaced":
				os.Remove(p.Files[0])
				os.WriteFile(p.Files[0], []byte(doc.Text), 0640)
			case "symlink":
				other := filepath.Join(p.Directory, "other")
				os.WriteFile(other, []byte(doc.Text), 0640)
				os.Remove(p.Files[0])
				os.Symlink(other, p.Files[0])
			case "missing":
				os.Remove(p.Files[0])
			case "bad-yaml":
				text = "services: [\n"
			case "invalid-utf8":
				text = string([]byte{255})
			case "oversized":
				text = strings.Repeat("a", ComposeFileLimit+1)
			}
			if _, err = d.SaveComposeFile(ctx, *doc, text); err == nil {
				t.Fatal("unsafe save accepted")
			}
		})
	}
}
