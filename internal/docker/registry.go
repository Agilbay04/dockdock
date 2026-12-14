package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"

	"dockdock/internal/safetext"
)

var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// ComposeProject stores explicit path metadata only. No file/environment contents.
type ComposeProject struct {
	Name       string   `json:"name"`
	Directory  string   `json:"directory"`
	Files      []string `json:"files"`
	Endpoint   string   `json:"endpoint"`
	Registered bool     `json:"-"`
	remote     bool     // Display hint only; source authority always revalidated privately.
	localBound bool
}

type registryDocument struct {
	Version  int              `json:"version"`
	Projects []ComposeProject `json:"projects"`
}

type Registry struct {
	Path string
	mu   sync.Mutex
}

func RegistryPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "dockdock", "projects.json"), nil
}

func (s *Registry) Read() ([]ComposeProject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *Registry) read() ([]ComposeProject, error) {
	info, err := os.Lstat(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return []ComposeProject{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("Compose registry must be a private regular file (0600)")
	}
	if info.Size() > 256*1024 {
		return nil, fmt.Errorf("Compose registry exceeds metadata limit")
	}
	b, err := os.ReadFile(s.Path)
	if err != nil {
		return nil, err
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
	for i := range doc.Projects {
		p := &doc.Projects[i]
		if err = validateProjectMetadata(*p); err != nil {
			return nil, err
		}
		p.Registered = true
	}
	return doc.Projects, nil
}

func validateProjectMetadata(p ComposeProject) error {
	if !projectName.MatchString(p.Name) || p.Endpoint == "" || !filepath.IsAbs(p.Directory) || safetext.OneLine(p.Directory) != p.Directory || len(p.Files) == 0 || len(p.Files) > 16 {
		return fmt.Errorf("invalid Compose project metadata")
	}
	for _, f := range p.Files {
		if !filepath.IsAbs(f) || safetext.OneLine(f) != f {
			return fmt.Errorf("Compose file paths must be absolute and control-free")
		}
	}
	return nil
}

func (s *Registry) Register(ctx context.Context, p ComposeProject) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateProjectMetadata(p); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	projects, err := s.read()
	if err != nil {
		return err
	}
	found := false
	for i, current := range projects {
		if current.Name == p.Name && current.Endpoint == p.Endpoint {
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
		return projects[i].Endpoint+projects[i].Name < projects[j].Endpoint+projects[j].Name
	})
	return s.write(ctx, projects)
}

// write publishes private metadata atomically; the caller holds mu.
func (s *Registry) write(ctx context.Context, projects []ComposeProject) error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("registry directory must not be a symlink")
	}
	if err = os.Chmod(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".projects-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err = enc.Encode(registryDocument{Version: 1, Projects: projects}); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	ok = true
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(temp, s.Path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err == nil {
		err = d.Sync()
		d.Close()
	}
	return err
}
func SameProject(a, b *ComposeProject) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.Name != b.Name || a.Directory != b.Directory || a.Endpoint != b.Endpoint || a.Registered != b.Registered || len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.Files {
		if a.Files[i] != b.Files[i] {
			return false
		}
	}
	return true
}
