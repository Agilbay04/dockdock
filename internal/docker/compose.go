package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const composeLabelFormat = `{"Project":{{json (.Label "com.docker.compose.project")}},"Directory":{{json (.Label "com.docker.compose.project.working_dir")}},"Files":{{json (.Label "com.docker.compose.project.config_files")}}}`

func (d Docker) registry() (*Registry, error) {
	if d.Store != nil {
		return d.Store, nil
	}
	path, err := RegistryPath()
	if err != nil {
		return nil, err
	}
	return &Registry{Path: path}, nil
}

func projectAvailable(p ComposeProject) bool {
	if p.SourceScope == ComposeSourceServer || (p.remote && !p.localBound) {
		return false
	}
	if validateProjectMetadata(p) != nil {
		return false
	}
	info, err := os.Stat(p.Directory)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, f := range p.Files {
		info, err = os.Stat(f)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func (d Docker) composeProjects(ctx context.Context) ([]Resource, error) {
	store, err := d.registry()
	if err != nil {
		return nil, err
	}
	registered, err := store.Read()
	if err != nil {
		return nil, err
	}
	projects := map[string]ComposeProject{}
	states := map[string]string{}
	serverConflicts := map[string]bool{}
	for _, p := range registered {
		if p.Endpoint == d.Endpoint.Identity() {
			projects[p.Name] = p
			states[p.Name] = "registered"
		}
	}
	b, err := d.run(ctx, "compose", "ls", "--all", "--format", "json")
	if err != nil {
		return nil, fmt.Errorf("Docker Compose unavailable (install/configure the Compose plugin): %w", err)
	}
	if len(b) > OutputLimit {
		return nil, ErrOutputLimit
	}
	var list []struct {
		Name        string
		Status      string
		ConfigFiles string
	}
	if err = json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("invalid Compose project JSON: %w", err)
	}
	for _, item := range list {
		if !projectName.MatchString(item.Name) {
			return nil, fmt.Errorf("invalid Compose project name")
		}
		states[item.Name] = item.Status
		if existing, ok := projects[item.Name]; ok && existing.Registered {
			if existing.SourceScope == ComposeSourceServer && !slices.Equal(strings.Split(item.ConfigFiles, ","), existing.Files) {
				serverConflicts[item.Name] = true
			}
			continue
		}
		files := []string{}
		for _, f := range strings.Split(item.ConfigFiles, ",") {
			if strings.TrimSpace(f) != "" {
				files = append(files, strings.TrimSpace(f))
			}
		}
		dir := ""
		if len(files) > 0 {
			dir = filepath.Dir(files[0])
		}
		projects[item.Name] = ComposeProject{Name: item.Name, Directory: dir, Files: files, Endpoint: d.Endpoint.Identity()}
	}
	labels, err := d.run(ctx, "container", "ls", "--all", "--filter", "label=com.docker.compose.project", "--format", composeLabelFormat)
	if err != nil {
		return nil, err
	}
	if len(labels) > OutputLimit {
		return nil, ErrOutputLimit
	}
	dec := json.NewDecoder(bytes.NewReader(labels))
	for {
		var item struct {
			Project   string
			Directory string
			Files     string
		}
		err = dec.Decode(&item)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid Compose label metadata JSON: %w", err)
		}
		if !projectName.MatchString(item.Project) {
			return nil, fmt.Errorf("invalid Compose project label")
		}
		p, exists := projects[item.Project]
		if p.Registered {
			if p.SourceScope == ComposeSourceServer {
				if item.Directory != p.Directory || !slices.Equal(strings.Split(item.Files, ","), p.Files) {
					serverConflicts[item.Project] = true
				} else if states[item.Project] == "registered" {
					states[item.Project] = "discovered" // label evidence alone cannot imply lifecycle
				}
			}
			continue
		}
		if !exists {
			p = ComposeProject{Name: item.Project, Endpoint: d.Endpoint.Identity()}
			states[item.Project] = "discovered"
		}
		if item.Directory != "" {
			p.Directory = item.Directory
		}
		if item.Files != "" {
			p.Files = nil
			for _, f := range strings.Split(item.Files, ",") {
				p.Files = append(p.Files, strings.TrimSpace(f))
			}
		}
		projects[item.Project] = p
	}
	rows := []Resource{}
	for n, p := range projects {
		p := p
		p.remote = d.Endpoint.Remote()
		p.localBound = p.Registered && p.SourceScope != ComposeSourceServer
		p.Files = append([]string{}, p.Files...)
		summary := "discovered · " + p.Directory
		if p.Registered {
			summary = "registered · " + p.Directory
		}
		if p.SourceScope == ComposeSourceServer {
			summary = "registered on server · " + p.Directory
			if serverConflicts[n] {
				states[n] = composeServerConflict
			}
		} else if !projectAvailable(p) {
			summary = strings.SplitN(summary, " · ", 2)[0] + " · files unavailable locally — Source → Attach existing files"
		}
		rows = append(rows, Resource{Kind: Compose, Key: n, ID: n, Name: n, Target: n, State: states[n], Summary: summary, Project: &p})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}
