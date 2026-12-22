package docker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v3"
)

const ComposeFileLimit = 256 * 1024

type ComposeDocument struct {
	New           bool // Unsaved, explicitly approved local Create draft; never live discovery.
	creation      *Operation
	Project       ComposeProject
	Index         int
	Path          string
	Text          string
	digest        [32]byte
	identity      os.FileInfo
	directory     os.FileInfo
	remoteVersion []byte // private remote file/directory version, never serialized
	remoteCapture *remoteDocumentCapture
}

type ComposeFileBackend interface {
	OpenComposeFile(context.Context, ComposeProject, int) (*ComposeDocument, error)
	SaveComposeFile(context.Context, ComposeDocument, string) (*ComposeDocument, error)
}

// validateComposeBinding authorizes exact name, endpoint, directory and ordered
// file paths using fresh Docker discovery or a private explicitly approved binding.
// Registered is only a routing hint, never an authorization boolean.
func (d Docker) validateComposeBinding(ctx context.Context, p ComposeProject) error {
	return d.validateComposeSelection(ctx, p, true)
}

// Selecting an existing remote project for explicit Attach needs discovery, not
// permission to read its daemon-supplied source paths.
func (d Docker) validateComposeSelection(ctx context.Context, p ComposeProject, source bool) error {
	if d.Endpoint.Context != "" && d.Exec == nil {
		return fmt.Errorf("pinned Docker context unavailable")
	}
	if err := d.verify(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.Endpoint != d.Endpoint.Identity() || !projectName.MatchString(p.Name) {
		return fmt.Errorf("Compose source mapping invalid; reopen Source or Attach existing files")
	}
	if source && p.SourceScope == ComposeSourceServer {
		return fmt.Errorf("Compose source is on the SSH server; use Remote Compose")
	}
	if !p.Registered {
		if source && d.Endpoint.Remote() {
			return fmt.Errorf("Remote Compose source requires an explicit local binding; Attach existing local files")
		}
		if d.Exec == nil {
			return fmt.Errorf("Compose discovery unavailable; reopen Source")
		}
		rows, err := d.composeProjects(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if SameProject(r.Project, &p) {
				return nil
			}
		}
		return fmt.Errorf("Compose project/endpoint/ordered paths changed; reopen Source")
	}
	if validateProjectMetadata(p) != nil {
		return fmt.Errorf("invalid private Compose source binding")
	}
	store, err := d.registry()
	if err != nil {
		return err
	}
	projects, err := store.Read()
	if err != nil {
		return err
	}
	for _, current := range projects {
		if SameProject(&current, &p) {
			return nil
		}
	}
	return fmt.Errorf("Compose source association changed/unavailable; reopen Source or Attach existing files")
}

func openEditorRoot(path string) (*os.Root, os.FileInfo, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, nil, fmt.Errorf("Attach a clean absolute existing local file path")
	}
	dir := filepath.Dir(path)
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return nil, nil, fmt.Errorf("Compose directory unavailable or symlink; Attach an existing materialized local copy")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	info, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	return root, info, nil
}

func readEditorFile(ctx context.Context, root *os.Root, name string) ([]byte, os.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, nil, fmt.Errorf("Compose file unavailable; Attach an existing available local file")
	}
	if !info.Mode().IsRegular() || info.Size() > ComposeFileLimit {
		return nil, nil, fmt.Errorf("Compose file must be a regular non-symlink file ≤256 KiB")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, nil, fmt.Errorf("Compose file changed while opening")
	}
	b, err := io.ReadAll(io.LimitReader(f, ComposeFileLimit+1))
	if err != nil {
		return nil, nil, err
	}
	after, err := root.Lstat(name)
	if err != nil || !os.SameFile(info, after) || !after.Mode().IsRegular() || !info.ModTime().Equal(after.ModTime()) || info.Size() != after.Size() {
		return nil, nil, fmt.Errorf("Compose file changed while reading")
	}
	if len(b) > ComposeFileLimit || !utf8.Valid(b) {
		return nil, nil, fmt.Errorf("Compose file must be UTF-8 and ≤256 KiB")
	}
	return b, after, ctx.Err()
}

func (d Docker) OpenComposeFile(parent context.Context, p ComposeProject, index int) (*ComposeDocument, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	if err := d.validateComposeBinding(ctx, p); err != nil {
		return nil, err
	}
	if index < 0 || index >= len(p.Files) {
		return nil, fmt.Errorf("select an existing local Compose file")
	}
	root, dir, err := openEditorRoot(p.Files[index])
	if err != nil {
		return nil, err
	}
	defer root.Close()
	b, info, err := readEditorFile(ctx, root, filepath.Base(p.Files[index]))
	if err != nil {
		return nil, err
	}
	p.Files = append([]string{}, p.Files...)
	return &ComposeDocument{Project: p, Index: index, Path: p.Files[index], Text: string(b), digest: sha256.Sum256(b), identity: info, directory: dir}, nil
}

func validateEditorYAML(text string) error {
	if len(text) > ComposeFileLimit || !utf8.ValidString(text) {
		return fmt.Errorf("Compose text must be UTF-8 and ≤256 KiB")
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	var node yaml.Node
	if err := dec.Decode(&node); err != nil {
		return fmt.Errorf("Invalid YAML syntax (contents omitted); correct the document before Save")
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("Compose YAML must be a single mapping document")
	}
	var next yaml.Node
	if dec.Decode(&next) != io.EOF {
		return fmt.Errorf("Compose YAML must contain exactly one document")
	}
	return nil
}

func (d Docker) SaveComposeFile(parent context.Context, doc ComposeDocument, text string) (*ComposeDocument, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	if doc.New {
		return d.saveNewCompose(ctx, doc, text)
	}
	if err := d.validateComposeBinding(ctx, doc.Project); err != nil {
		return nil, err
	}
	if doc.Index < 0 || doc.Index >= len(doc.Project.Files) || doc.Path != doc.Project.Files[doc.Index] || doc.identity == nil {
		return nil, fmt.Errorf("invalid editor identity; reopen file")
	}
	root, dir, err := openEditorRoot(doc.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if !os.SameFile(dir, doc.directory) {
		return nil, fmt.Errorf("Compose directory replaced; reopen file")
	}
	name := filepath.Base(doc.Path)
	check := func() error {
		b, info, e := readEditorFile(ctx, root, name)
		if e != nil {
			return e
		}
		if !os.SameFile(info, doc.identity) || info.Mode() != doc.identity.Mode() || !info.ModTime().Equal(doc.identity.ModTime()) || sha256.Sum256(b) != doc.digest {
			return fmt.Errorf("Compose file changed/replaced externally; unsaved text retained. Reopen to review")
		}
		return nil
	}
	if err = check(); err != nil {
		return nil, err
	}
	if text == doc.Text {
		return &doc, nil
	} // No-op does not rewrite, reformat or chmod.
	if err = validateEditorYAML(text); err != nil {
		return nil, err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return nil, err
	}
	tmp := fmt.Sprintf(".dockdock-compose-%x", random)
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	defer root.Remove(tmp)
	closed := false
	defer func() {
		if !closed {
			f.Close()
		}
	}()
	if _, err = f.WriteString(text); err != nil {
		return nil, err
	}
	if err = f.Chmod(doc.identity.Mode().Perm()); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	closed = true
	if err = check(); err != nil {
		return nil, err
	}
	// Recheck both the registration and directory binding immediately before rename.
	if err = d.validateComposeBinding(ctx, doc.Project); err != nil {
		return nil, err
	}
	currentDir, err := os.Stat(filepath.Dir(doc.Path))
	if err != nil || !os.SameFile(currentDir, dir) {
		return nil, fmt.Errorf("Compose directory changed; unsaved text retained")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = root.Rename(tmp, name); err != nil {
		return nil, err
	}
	// Read the exact written target before reporting success. Do not invoke Docker.
	b, info, err := readEditorFile(ctx, root, name)
	if err != nil {
		return nil, err
	}
	if string(b) != text {
		return nil, fmt.Errorf("Compose file changed after Save; unsaved text retained")
	}
	doc.Text = text
	doc.digest = sha256.Sum256(b)
	doc.identity = info
	directory, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	err = directory.Sync()
	directory.Close()
	if err != nil {
		return nil, err
	}
	return &doc, nil
}
