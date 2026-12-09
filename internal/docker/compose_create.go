package docker

import (
	"context"
	"dockdock/internal/safetext"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type ComposeCreateBackend interface {
	CreateComposeDraft(context.Context, Operation) (*ComposeDocument, error)
}

func (d Docker) prepareComposeCreate(ctx context.Context, draft Draft) (Operation, error) {
	o := Operation{Draft: draft, Budget: 5 * time.Second}
	name, path := draft.Values["name"], draft.Values["directory"]
	if !projectName.MatchString(name) || len(name) > 255 {
		return o, fmt.Errorf("invalid Compose project name")
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || safetext.OneLine(path) != path {
		return o, fmt.Errorf("choose a clean absolute NEW directory path")
	}
	root, info, err := openEditorRoot(path)
	if err != nil {
		return o, err
	}
	defer root.Close()
	if _, err = root.Lstat(filepath.Base(path)); !os.IsNotExist(err) {
		return o, fmt.Errorf("new directory must not exist; parent must already exist")
	}
	if err = d.requireUnusedComposeName(ctx, name); err != nil {
		return o, err
	}
	store, err := d.registry()
	if err != nil {
		return o, err
	}
	o.RegistryState, err = registryState(store)
	if err != nil {
		return o, err
	}
	o.Project = &ComposeProject{Name: name, Directory: path, Files: []string{filepath.Join(path, "compose.yaml")}, Endpoint: d.Endpoint.Identity()}
	o.createParent = info
	o.Preview = []string{"Project: " + name, "NEW directory: " + path, "NEW file: " + o.Project.Files[0], "Approve opens an unsaved YAML editor. Nothing is written until explicit Save.", "Save creates only this directory (0700), compose.yaml (0600), and private path metadata.", "Cancel/discard before Save leaves nothing. Never runs Up, pull or build."}
	return o, nil
}

func (d Docker) checkCreate(ctx context.Context, o Operation) (*os.Root, error) {
	if o.Draft.Kind != "compose.create" || o.Project == nil || o.createParent == nil {
		return nil, fmt.Errorf("missing approved Create scope")
	}
	if err := d.validateOperation(ctx, o); err != nil {
		return nil, err
	}
	root, info, err := openEditorRoot(o.Project.Directory)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, o.createParent) {
		root.Close()
		return nil, fmt.Errorf("Create parent replaced; review again")
	}
	if _, err = root.Lstat(filepath.Base(o.Project.Directory)); !os.IsNotExist(err) {
		root.Close()
		return nil, fmt.Errorf("Create target now exists; nothing overwritten")
	}
	return root, nil
}

func (d Docker) CreateComposeDraft(ctx context.Context, o Operation) (*ComposeDocument, error) {
	root, err := d.checkCreate(ctx, o)
	if err != nil {
		return nil, err
	}
	root.Close()
	p := *o.Project
	p.Files = append([]string{}, p.Files...)
	return &ComposeDocument{New: true, creation: &o, Project: p, Path: p.Files[0], Text: "services: {}\n"}, nil
}

func openCreatedComposeDirectory(root *os.Root, name string, owned os.FileInfo) (*os.Root, error) {
	current, err := root.Lstat(name)
	if err != nil || !current.IsDir() || !os.SameFile(current, owned) {
		return nil, fmt.Errorf("partial Create: created directory replaced; no file written")
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(opened, owned) {
		dir.Close()
		return nil, fmt.Errorf("partial Create: directory changed while opening; no file written")
	}
	return dir, nil
}

func (d Docker) saveNewCompose(ctx context.Context, doc ComposeDocument, text string) (result *ComposeDocument, err error) {
	if doc.creation == nil || !SameProject(&doc.Project, doc.creation.Project) || doc.Index != 0 || doc.Path != doc.Project.Files[0] {
		return nil, fmt.Errorf("invalid new-file source authority; review Create again")
	}
	if err = validateEditorYAML(text); err != nil {
		return nil, err
	}
	root, err := d.checkCreate(ctx, *doc.creation)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.Base(doc.Project.Directory)
	if err = root.Mkdir(name, 0700); err != nil {
		return nil, err
	}
	owned, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("Create directory exists but identity unavailable; inspect %s", doc.Project.Directory)
	}
	dir, err := openCreatedComposeDirectory(root, name, owned)
	if err != nil {
		if current, e := root.Lstat(name); e == nil && current.IsDir() && os.SameFile(current, owned) {
			if e = root.Remove(name); e != nil {
				return nil, fmt.Errorf("%w; partial Create: empty-directory cleanup failed at %s", err, doc.Project.Directory)
			}
		}
		return nil, err
	}
	defer dir.Close()
	committed := false
	var fileInfo os.FileInfo
	defer func() {
		if committed {
			return
		}
		// Remove only our exact inode, and only an empty owned directory. Never recurse.
		if current, e := dir.Lstat("compose.yaml"); e == nil && fileInfo != nil && os.SameFile(current, fileInfo) {
			if e = dir.Remove("compose.yaml"); e != nil {
				err = fmt.Errorf("%w; partial Create: file cleanup failed at %s", err, doc.Path)
			}
		}
		if current, e := root.Lstat(name); e == nil && os.SameFile(current, owned) {
			if e = root.Remove(name); e != nil {
				err = fmt.Errorf("%w; partial Create: owned directory retained at %s", err, doc.Project.Directory)
			}
		} else {
			err = fmt.Errorf("%w; partial Create: owned directory moved/replaced; not removed recursively; inspect reviewed path %s", err, doc.Project.Directory)
		}
	}()
	f, err := dir.OpenFile("compose.yaml", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	fileInfo, err = f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	// Endpoint and parent must still match before publishing metadata.
	if err = d.validateOperation(ctx, *doc.creation); err != nil {
		return nil, err
	}
	current, e := os.Stat(filepath.Dir(doc.Project.Directory))
	if e != nil || !os.SameFile(current, doc.creation.createParent) {
		return nil, fmt.Errorf("Create parent changed during Save")
	}
	current, e = root.Lstat(name)
	if e != nil || !current.IsDir() || !os.SameFile(current, owned) {
		return nil, fmt.Errorf("Create directory changed during Save; no metadata published")
	}
	content, current, e := readEditorFile(ctx, dir, "compose.yaml")
	if e != nil || !os.SameFile(current, fileInfo) || string(content) != text {
		return nil, fmt.Errorf("Create file changed during Save; no metadata published")
	}
	p := doc.Project
	p.Registered = true
	store, err := d.registry()
	if err != nil {
		return nil, err
	}
	err = store.Register(ctx, p)
	// A post-rename sync failure may have published metadata: retain files honestly.
	projects, readErr := store.Read()
	for _, stored := range projects {
		if SameProject(&stored, &p) {
			committed = true
		}
	}
	if err != nil {
		if committed {
			return nil, fmt.Errorf("Create persisted but metadata durability failed; reopen Source: %w", err)
		}
		return nil, err
	}
	if readErr != nil || !committed {
		committed = true
		return nil, fmt.Errorf("partial Create: metadata readback uncertain; files retained at %s", doc.Path)
	}
	result, err = d.OpenComposeFile(ctx, p, 0)
	if err != nil {
		return nil, fmt.Errorf("Create saved; reopen Source for readback: %w", err)
	}
	return result, nil
}
