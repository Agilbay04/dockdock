package docker

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSDKBuildContextContents(t *testing.T) {
	root := t.TempDir()
	external := filepath.Join(t.TempDir(), "Dockerfile")
	files := map[string]string{".dockerignore": "secret\n*.tmp\n!keep.tmp\n", "app": "ok", "secret": "hidden", "keep.tmp": "keep", "drop.tmp": "drop"}
	for p, s := range files {
		if err := os.WriteFile(filepath.Join(root, p), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(external, []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("secret", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	r, name, err := sdkBuildContext(context.Background(), root, external)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got := map[string]string{}
	tr := tar.NewReader(r)
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(tr)
		if e != nil {
			t.Fatal(e)
		}
		got[h.Name] = string(b)
		if h.Name == "link" && (h.Typeflag != tar.TypeSymlink || h.Linkname != "secret") {
			t.Fatalf("link: %#v", h)
		}
	}
	if got[name] != "FROM scratch\n" || got["app"] != "ok" || got["keep.tmp"] != "keep" {
		t.Fatalf("contents: %#v dockerfile=%q", got, name)
	}
	if _, ok := got["secret"]; ok {
		t.Fatal("secret included")
	}
	if _, ok := got["drop.tmp"]; ok {
		t.Fatal("ignored file included")
	}
}

func TestSDKBuildContextDockerfileIgnorePrecedenceAndSymlinkExclusion(t *testing.T) {
	root := t.TempDir()
	for name, contents := range map[string]string{"Dockerfile": "FROM scratch\n", ".dockerignore": "only-specific\n", "Dockerfile.dockerignore": "only-root\nlink\n", "only-root": "root", "only-specific": "specific"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("only-specific", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	r, _, err := sdkBuildContext(context.Background(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got := map[string]bool{}
	tr := tar.NewReader(r)
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		got[h.Name] = true
	}
	if got["only-root"] || got["link"] || !got["only-specific"] {
		t.Fatalf("unexpected entries: %v", got)
	}
}

func TestSDKBuildContextCancelWhileStreaming(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte("FROM scratch"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r, _, err := sdkBuildContext(ctx, root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cancel()
	_, err = io.ReadAll(r)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestSDKBuildContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, _, err := sdkBuildContext(ctx, t.TempDir(), "")
	if r != nil {
		r.Close()
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
