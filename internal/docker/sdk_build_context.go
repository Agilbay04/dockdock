package docker

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/moby/patternmatcher"
	"github.com/moby/patternmatcher/ignorefile"
)

// sdkBuildContext streams a Docker-compatible context archive. The returned
// Dockerfile name is relative to the archive, including for external files.
// Closing the reader stops the producer; callers must always close it.
func sdkBuildContext(ctx context.Context, directory, dockerfile string) (io.ReadCloser, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	root, err := filepath.Abs(directory)
	if err != nil {
		return nil, "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, "", err
	}
	if !info.IsDir() {
		return nil, "", fmt.Errorf("build context is not a directory")
	}
	if dockerfile == "" {
		dockerfile = filepath.Join(root, "Dockerfile")
	} else if !filepath.IsAbs(dockerfile) {
		dockerfile = filepath.Join(root, dockerfile)
	}
	dockerfile, err = filepath.Abs(dockerfile)
	if err != nil {
		return nil, "", err
	}
	df, err := os.Lstat(dockerfile)
	if err != nil {
		return nil, "", err
	}
	if !df.Mode().IsRegular() {
		return nil, "", fmt.Errorf("Dockerfile must be a regular file")
	}
	rel, err := filepath.Rel(root, dockerfile)
	if err != nil {
		return nil, "", err
	}
	external := rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel)
	// Reject Dockerfiles reached through directory symlinks: lexical containment
	// alone must never turn an external source into an in-context path.
	resolved, err := filepath.EvalSymlinks(dockerfile)
	if err != nil {
		return nil, "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, "", err
	}
	realRel, err := filepath.Rel(resolvedRoot, resolved)
	if err != nil {
		return nil, "", err
	}
	if !external && (realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) || filepath.IsAbs(realRel)) {
		return nil, "", fmt.Errorf("Dockerfile escapes build context")
	}
	ignore := dockerfile + ".dockerignore"
	f, err := os.Open(ignore)
	if errors.Is(err, os.ErrNotExist) {
		f, err = os.Open(filepath.Join(root, ".dockerignore"))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	var patterns []string
	if err == nil {
		patterns, err = ignorefile.ReadAll(f)
		closeErr := f.Close()
		if err != nil {
			return nil, "", err
		}
		if closeErr != nil {
			return nil, "", closeErr
		}
	}
	matcher, err := patternmatcher.New(patterns)
	if err != nil {
		return nil, "", err
	}
	if external {
		for i := 0; ; i++ {
			rel = fmt.Sprintf(".dockdock-external-dockerfile-%d", i)
			if _, err = os.Lstat(filepath.Join(root, rel)); errors.Is(err, os.ErrNotExist) {
				break
			} else if err != nil {
				return nil, "", err
			}
		}
	}
	name := filepath.ToSlash(rel)
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = pw.CloseWithError(ctx.Err())
		case <-done:
		}
	}()
	go func() {
		defer close(done)
		err := writeSDKBuildArchive(ctx, pw, root, dockerfile, name, external, df, matcher)
		_ = pw.CloseWithError(err)
	}()
	return pr, name, nil
}

func writeSDKBuildArchive(ctx context.Context, out io.Writer, root, dockerfile, name string, external bool, expectedDockerfile os.FileInfo, matcher *patternmatcher.PatternMatcher) error {
	tw := tar.NewWriter(out)
	rooted, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rooted.Close()
	err = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		archiveName := filepath.ToSlash(rel)
		excluded, err := matcher.MatchesOrParentMatches(archiveName)
		if err != nil {
			return err
		}
		if excluded && archiveName != name {
			return nil
		}
		if !info.IsDir() && !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf("unsupported context file %s", rel)
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		h, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		h.Name = archiveName
		if info.IsDir() {
			h.Name += "/"
		}
		if err = tw.WriteHeader(h); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, e := rooted.Open(rel)
			if e != nil {
				return e
			}
			actual, e := f.Stat()
			if e == nil && (!actual.Mode().IsRegular() || !os.SameFile(info, actual)) {
				e = fmt.Errorf("context file changed: %s", rel)
			}
			if e == nil {
				_, e = io.Copy(tw, &sdkBuildContextReader{ctx: ctx, r: f})
			}
			ce := f.Close()
			if e != nil {
				return e
			}
			return ce
		}
		return nil
	})
	if err != nil {
		return err
	}
	if external {
		f, err := os.Open(dockerfile)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		original, err := os.Lstat(dockerfile)
		if err != nil {
			return err
		}
		if !original.Mode().IsRegular() || !os.SameFile(info, original) || !os.SameFile(info, expectedDockerfile) {
			return fmt.Errorf("external Dockerfile changed")
		}
		h, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		h.Name = name
		if err = tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err = io.Copy(tw, &sdkBuildContextReader{ctx: ctx, r: f}); err != nil {
			return err
		}
	}
	return tw.Close()
}

type sdkBuildContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *sdkBuildContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}
