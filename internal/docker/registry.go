package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"dockdock/internal/safetext"
	"github.com/gofrs/flock"
)

var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

type ComposeSourceScope string

const ComposeSourceServer ComposeSourceScope = "ssh-server" // omitted for legacy client-local bindings

// ComposeProject stores explicit path metadata only. No file/environment contents.
type ComposeProject struct {
	Name        string             `json:"name"`
	Directory   string             `json:"directory"`
	Files       []string           `json:"files"`
	Endpoint    string             `json:"endpoint"`
	SourceScope ComposeSourceScope `json:"source_scope,omitempty"`
	Registered  bool               `json:"-"`
	remote      bool               // Display hint only; source authority always revalidated privately.
	localBound  bool
}

type registryDocument struct {
	Version  int              `json:"version"`
	Projects []ComposeProject `json:"projects"`
}

type Registry struct{ Path string }

const registryLimit = 256 * 1024

func RegistryPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "dockdock", "projects.json"), nil
}

func (s *Registry) Read() ([]ComposeProject, error) { return s.read() }

func (s *Registry) root() (*os.Root, error) {
	dir := filepath.Dir(s.Path)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || (os.Getuid() >= 0 && !ownedUnixInfo(info)) {
		return nil, fmt.Errorf("registry directory must be owned")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		root.Close()
		return nil, fmt.Errorf("registry directory changed")
	}
	return root, nil
}

func (s *Registry) read() ([]ComposeProject, error) {
	root, err := s.root()
	if errors.Is(err, os.ErrNotExist) {
		return []ComposeProject{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := openFingerprintFile(root, filepath.Base(s.Path))
	if errors.Is(err, os.ErrNotExist) {
		return []ComposeProject{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || (os.Getuid() >= 0 && !privateLastInfo(info)) {
		return nil, fmt.Errorf("Compose registry must be a private regular file (0600)")
	}
	if info.Size() > registryLimit {
		return nil, fmt.Errorf("Compose registry exceeds metadata limit")
	}
	b, err := io.ReadAll(io.LimitReader(f, registryLimit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > registryLimit {
		return nil, fmt.Errorf("Compose registry exceeds metadata limit")
	}
	var doc registryDocument
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid Compose registry: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("trailing registry data")
	}
	if doc.Version != 1 || len(doc.Projects) > 256 {
		return nil, fmt.Errorf("unsupported Compose registry version/size")
	}
	seen := map[[2]string]bool{}
	for i := range doc.Projects {
		p := &doc.Projects[i]
		if err = validateProjectMetadata(*p); err != nil {
			return nil, err
		}
		key := [2]string{p.Endpoint, p.Name}
		if seen[key] {
			return nil, fmt.Errorf("duplicate Compose project registration")
		}
		seen[key] = true
		p.Registered = true
	}
	return doc.Projects, nil
}

func validateProjectMetadata(p ComposeProject) error {
	if !projectName.MatchString(p.Name) || p.Endpoint == "" {
		return fmt.Errorf("invalid Compose project metadata")
	}
	switch p.SourceScope {
	case ComposeSourceServer:
		return validateServerFiles(p.Directory, p.Files)
	case "":
	default:
		return fmt.Errorf("unsupported Compose source scope")
	}
	if !filepath.IsAbs(p.Directory) || safetext.OneLine(p.Directory) != p.Directory || len(p.Files) == 0 || len(p.Files) > 16 {
		return fmt.Errorf("invalid Compose project metadata")
	}
	for _, f := range p.Files {
		if !filepath.IsAbs(f) || safetext.OneLine(f) != f {
			return fmt.Errorf("Compose file paths must be absolute and control-free")
		}
	}
	return nil
}

func projectsState(projects []ComposeProject) string {
	b, _ := json.Marshal(projects)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Writers cooperate on a stable, separate lock in the private state directory;
// never remove it or lock the registry inode that atomic publication replaces.
func (s *Registry) lock(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return nil, err
	}
	root, err := s.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := s.Path + ".lock"
	// Preserve the existing registry's private-directory policy, but apply it
	// to the opened directory before creating any lock or staging metadata.
	if os.Getuid() >= 0 {
		fd, err := root.Open(".")
		if err != nil {
			return nil, err
		}
		info, err := fd.Stat()
		if err == nil && info.Mode().Perm() != 0700 {
			err = fd.Chmod(0700)
		}
		fd.Close()
		if err != nil {
			return nil, err
		}
	}
	if info, err := root.Lstat(filepath.Base(path)); err == nil {
		if !info.Mode().IsRegular() || (os.Getuid() >= 0 && !privateLastInfo(info)) {
			return nil, fmt.Errorf("registry lock must be private and regular")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l := flock.New(path, flock.SetPermissions(0600))
	ok, err := l.TryLockContext(ctx, 20*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("could not lock Compose registry")
	}
	return func() { _ = l.Close() }, nil
}

func (s *Registry) Register(ctx context.Context, p ComposeProject) error {
	return s.register(ctx, p, "", false)
}

func (s *Registry) registerApproved(ctx context.Context, p ComposeProject, state string, insertOnly bool) error {
	if state == "" {
		return fmt.Errorf("missing reviewed Compose registry state")
	}
	return s.register(ctx, p, state, insertOnly)
}

func (s *Registry) register(ctx context.Context, p ComposeProject, state string, insertOnly bool) error {
	if err := validateProjectMetadata(p); err != nil {
		return err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	projects, err := s.read()
	if err != nil {
		return err
	}
	if state != "" && state != projectsState(projects) {
		return fmt.Errorf("Compose registrations changed since confirmation; review again")
	}
	p.Registered = true
	found := false
	for i, current := range projects {
		if current.Name == p.Name && current.Endpoint == p.Endpoint {
			if insertOnly || current.SourceScope != p.SourceScope {
				return fmt.Errorf("Compose project already has a private registration; review again")
			}
			projects[i] = p
			found = true
			break
		}
	}
	if !found {
		projects = append(projects, p)
	}
	if len(projects) > 256 {
		return fmt.Errorf("Compose registry limited to 256 projects")
	}
	sort.Slice(projects, func(i, j int) bool {
		if projects[i].Endpoint == projects[j].Endpoint {
			return projects[i].Name < projects[j].Name
		}
		return projects[i].Endpoint < projects[j].Endpoint
	})
	if err = s.write(ctx, projects); err != nil {
		return err
	}
	return s.verifyPublication(projects)
}

func (s *Registry) verifyPublication(expected []ComposeProject) error {
	actual, err := s.read()
	if err != nil {
		return err
	}
	if projectsState(expected) != projectsState(actual) {
		return fmt.Errorf("Compose registration readback mismatch")
	}
	return nil
}

// write publishes private metadata atomically; caller holds the registry lock.
func (s *Registry) write(ctx context.Context, projects []ComposeProject) error {
	root, err := s.root()
	if err != nil {
		return err
	}
	defer root.Close()
	b, err := json.MarshalIndent(registryDocument{Version: 1, Projects: projects}, "", "  ")
	if err != nil {
		return err
	}
	if len(b)+1 > registryLimit {
		return fmt.Errorf("Compose registry exceeds metadata limit")
	}
	tmp := ".projects-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if _, err = f.Write(append(b, '\n')); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = root.Rename(tmp, filepath.Base(s.Path)); err != nil {
		return err
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func SameProject(a, b *ComposeProject) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.Name != b.Name || a.Directory != b.Directory || a.Endpoint != b.Endpoint || a.Registered != b.Registered || a.SourceScope != b.SourceScope || len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.Files {
		if a.Files[i] != b.Files[i] {
			return false
		}
	}
	return true
}
