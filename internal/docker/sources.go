package docker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"dockdock/internal/safetext"
)

func localDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) || safetext.OneLine(path) != path {
		return "", fmt.Errorf("choose an absolute local directory")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("local directory unavailable: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("local directory unavailable")
	}
	return resolved, nil
}

// openSourceParent walks from the volume root using pinned directory handles.
// Every component must be an actual directory, never a symlink. Root.OpenRoot
// confines a raced replacement; inode checks run before the handle is used.
func openSourceParent(path string) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || safetext.OneLine(path) != path {
		return nil, fmt.Errorf("source must use a clean absolute non-symlink path")
	}
	anchor := filepath.VolumeName(path) + string(filepath.Separator)
	relative, err := filepath.Rel(anchor, filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(anchor)
	if err != nil {
		return nil, err
	}
	if relative == "." {
		return root, nil
	}
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		info, e := root.Lstat(part)
		if e != nil || !info.IsDir() {
			root.Close()
			return nil, fmt.Errorf("source parent unavailable or symlink")
		}
		next, e := root.OpenRoot(part)
		if e != nil {
			root.Close()
			return nil, e
		}
		opened, e := next.Stat(".")
		current, checkErr := root.Lstat(part)
		if e != nil || checkErr != nil || !current.IsDir() || !os.SameFile(opened, info) || !os.SameFile(current, info) {
			next.Close()
			root.Close()
			return nil, fmt.Errorf("source parent changed while opening")
		}
		root.Close()
		root = next
	}
	return root, nil
}

// sourceDigest hashes a bounded tree through pinned directory handles. Never
// traverse the pathname again after capture: it may have been swapped meanwhile.
func sourceDigest(ctx context.Context, path string) (string, error) {
	parent, err := openSourceParent(path)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	name := filepath.Base(path)
	info, err := parent.Lstat(name)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	remaining := int64(64 * 1024 * 1024)
	entries := 0
	read := func(root *os.Root, name, relative string, info fs.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries++
		if entries > 10000 {
			return fmt.Errorf("source has too many files to fingerprint safely")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("source symlink requires a materialized local copy")
		}
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00", relative, info.Mode(), info.Size())
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("source contains a non-regular file")
		}
		if info.Size() > remaining {
			return fmt.Errorf("source exceeds 64 MiB fingerprint budget")
		}
		// Root.Open cannot follow a symlink outside this captured root. Identity and
		// type checks happen before copying any contents into the fingerprint.
		f, err := openFingerprintFile(root, name)
		if err != nil {
			return err
		}
		defer f.Close()
		opened, err := f.Stat()
		if err != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, info) {
			return fmt.Errorf("source file changed while opening")
		}
		current, err := root.Lstat(name)
		if err != nil || !current.Mode().IsRegular() || !os.SameFile(current, info) {
			return fmt.Errorf("source file changed while opening")
		}
		n, err := io.Copy(h, io.LimitReader(f, remaining+1))
		remaining -= n
		if remaining < 0 {
			return fmt.Errorf("source exceeds fingerprint budget")
		}
		return err
	}
	if info.IsDir() {
		root, openErr := parent.OpenRoot(name)
		if openErr != nil {
			return "", openErr
		}
		defer root.Close()
		opened, statErr := root.Stat(".")
		current, currentErr := parent.Lstat(name)
		if statErr != nil || currentErr != nil || !current.IsDir() || !os.SameFile(opened, info) || !os.SameFile(current, info) {
			return "", fmt.Errorf("source directory changed while opening")
		}
		err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			i, e := d.Info()
			if e != nil {
				return e
			}
			return read(root, p, filepath.FromSlash(p), i)
		})
	} else {
		err = read(parent, name, name, info)
	}
	if err != nil {
		return "", err
	}
	current, err := parent.Lstat(name)
	if err != nil || !os.SameFile(current, info) || current.Mode().Type() != info.Mode().Type() {
		return "", fmt.Errorf("source replaced while fingerprinting")
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func captureSource(ctx context.Context, path string) (sourceGuard, error) {
	digest, err := sourceDigest(ctx, path)
	return sourceGuard{Path: path, Digest: digest}, err
}
