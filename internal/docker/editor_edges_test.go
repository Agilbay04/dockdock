package docker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposeEditorSafeReadAndRegistryChange(t *testing.T) {
	for _, mode := range []string{"file-symlink", "parent-symlink", "unregistered-spoof", "missing", "oversize", "invalid-utf8", "registry-change"} {
		t.Run(mode, func(t *testing.T) {
			d, p := editorFixture(t)
			ctx := context.Background()
			doc, err := d.OpenComposeFile(ctx, p, 0)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "file-symlink":
				other := filepath.Join(p.Directory, "other")
				os.WriteFile(other, []byte(doc.Text), 0640)
				os.Remove(p.Files[0])
				os.Symlink(other, p.Files[0])
			case "parent-symlink":
				link := filepath.Join(t.TempDir(), "link")
				os.Symlink(p.Directory, link)
				p.Directory = link
				p.Files = []string{filepath.Join(link, "compose.yaml")}
				d.Store.Register(ctx, p)
			case "unregistered-spoof":
				os.Remove(d.Store.Path)
			case "missing":
				os.Remove(p.Files[0])
			case "oversize":
				os.WriteFile(p.Files[0], []byte(strings.Repeat("x", ComposeFileLimit+1)), 0640)
			case "invalid-utf8":
				os.WriteFile(p.Files[0], []byte{255}, 0640)
			case "registry-change":
				p.Files = []string{filepath.Join(p.Directory, "different.yaml")}
				d.Store.Register(ctx, p)
				if _, err = d.SaveComposeFile(ctx, *doc, "services: {}\n"); err == nil {
					t.Fatal("changed registration saved")
				}
				return
			}
			if _, err = d.OpenComposeFile(ctx, p, 0); err == nil {
				t.Fatal("unsafe read accepted")
			}
		})
	}
}
