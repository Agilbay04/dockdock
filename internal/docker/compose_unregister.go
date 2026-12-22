package docker

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (d Docker) prepareComposeUnregister(ctx context.Context, draft Draft) (Operation, error) {
	o := Operation{Draft: draft, Budget: 30 * time.Second, Destructive: true}
	r := draft.Resource
	if r.Kind != Compose || r.Project == nil || r.Key != r.Project.Name || r.ID != r.Project.Name || r.Name != r.Project.Name || r.Target != r.Project.Name {
		return o, fmt.Errorf("select an unchanged registered Compose project")
	}
	p := *r.Project
	p.Files = append([]string{}, p.Files...)
	if !p.Registered {
		return o, fmt.Errorf("This project is discovered only; no private registration to remove")
	}
	if err := d.validateComposeSelection(ctx, p, false); err != nil {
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
	o.Project = &p
	o.Preview = []string{"Unregister: metadata only", "Directory: " + p.Directory, "Keeps files, directories, Docker resources and volumes.", "Docker-discovered projects may remain visible."}
	if p.SourceScope == ComposeSourceServer {
		target, err := d.RemoteTarget()
		if err != nil {
			return o, err
		}
		o.Preview = append([]string{"SSH server: " + target.Host + " (" + target.Name + ")", "Server files (in order): " + strings.Join(p.Files, ", ")}, o.Preview...)
	}
	return o, nil
}

// RemoveExact compares the entire reviewed registry and exact ordered binding
// under the same lock as publication. It never opens the registered directory.
func (s *Registry) RemoveExact(ctx context.Context, expected ComposeProject, state string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !expected.Registered || validateProjectMetadata(expected) != nil {
		return fmt.Errorf("invalid private registration")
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
	if state == "" || state != projectsState(projects) {
		return fmt.Errorf("Compose registrations changed since confirmation; review again")
	}
	index := -1
	for i, p := range projects {
		if SameProject(&p, &expected) {
			if index >= 0 {
				return fmt.Errorf("ambiguous private registration")
			}
			index = i
		}
	}
	if index < 0 {
		return fmt.Errorf("private registration changed/unavailable; review again")
	}
	projects = append(projects[:index], projects[index+1:]...)
	if err = s.write(ctx, projects); err != nil {
		return err
	}
	return s.verifyPublication(projects)
}
