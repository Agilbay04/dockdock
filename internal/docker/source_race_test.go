package docker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// swapSourceContext deterministically changes the filesystem at the existing
// cancellation boundary, after fingerprint metadata capture but before Open.
// No goroutine sleeps or production test hooks are needed.
type swapSourceContext struct {
	context.Context
	once sync.Once
	swap func()
}

func (c *swapSourceContext) Err() error { c.once.Do(c.swap); return c.Context.Err() }

func TestSourceFingerprintNeverReadsReplacedDirectoryTree(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "source")
	outside := filepath.Join(parent, "outside")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "data.txt"), []byte("inside fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	outsideBytes := []byte("outside directory fixture bytes\n")
	if err := os.WriteFile(filepath.Join(outside, "data.txt"), outsideBytes, 0600); err != nil {
		t.Fatal(err)
	}
	rootInfo, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	fileInfo, err := os.Lstat(filepath.Join(outside, "data.txt"))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00", ".", rootInfo.Mode(), rootInfo.Size())
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00", "data.txt", fileInfo.Mode(), fileInfo.Size())
	h.Write(outsideBytes)
	outsideDigest := fmt.Sprintf("%x", h.Sum(nil))
	ctx := &swapSourceContext{Context: context.Background(), swap: func() {
		if err := os.Rename(path, path+".original"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(outside, path); err != nil {
			t.Fatal(err)
		}
	}}
	digest, err := sourceDigest(ctx, path)
	if err == nil {
		t.Fatalf("replaced directory accepted; outside directory fixture bytes actually hashed=%t (digest %s)", digest == outsideDigest, digest)
	}
	if digest != "" {
		t.Fatal("rejected fingerprint returned a digest")
	}
}

func TestSourceFingerprintNeverReadsSwappedOutsideFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source.txt")
	original := []byte("inside fixture\n")
	outsideBytes := []byte("outside private fixture bytes\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, outsideBytes, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	// On the old implementation, this exact digest proves the content read came
	// from the outside file, not just that a suspicious path was opened.
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00", filepath.Base(path), info.Mode(), info.Size())
	h.Write(outsideBytes)
	outsideDigest := fmt.Sprintf("%x", h.Sum(nil))
	swapped := false
	ctx := &swapSourceContext{Context: context.Background(), swap: func() {
		if err := os.Rename(path, path+".original"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Skip(err)
		}
		swapped = true
	}}
	digest, err := sourceDigest(ctx, path)
	if !swapped {
		t.Fatal("fixture did not exercise the metadata/open boundary")
	}
	if err == nil {
		t.Fatalf("fingerprint accepted swapped file; outside fixture bytes actually hashed=%t (digest %s)", digest == outsideDigest, digest)
	}
	if digest != "" {
		t.Fatal("rejected fingerprint returned a digest")
	}
}
