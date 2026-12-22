package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"dockdock/internal/safetext"
)

func registryState(store *Registry) (string, error) {
	projects, err := store.Read()
	if err != nil {
		return "", err
	}
	return projectsState(projects), nil
}

func (d Docker) prepareCompose(ctx context.Context, draft Draft) (Operation, error) {
	if draft.Kind == "compose.local.attach" && d.Endpoint.Remote() {
		return d.prepareServerAttach(ctx, draft)
	}
	o := Operation{Draft: draft, Budget: 30 * time.Second}
	v := draft.Values
	if draft.Kind == "compose.unregister" {
		return d.prepareComposeUnregister(ctx, draft)
	}
	if draft.Kind == "compose.create" {
		return d.prepareComposeCreate(ctx, draft)
	}
	var p ComposeProject
	if draft.Kind == "compose.attach" {
		if draft.Resource.Project == nil || draft.Resource.Kind != Compose || draft.Resource.Name != draft.Resource.Project.Name || draft.Resource.Target != draft.Resource.Project.Name {
			return o, fmt.Errorf("select an existing unchanged Compose project")
		}
		if draft.Resource.Project.SourceScope == ComposeSourceServer {
			return o, fmt.Errorf("unregister the on-server source before associating local files")
		}
		if err := d.validateComposeSelection(ctx, *draft.Resource.Project, false); err != nil {
			return o, err
		}
		v["name"] = draft.Resource.Project.Name
	}
	if draft.Kind == "compose.local.attach" || draft.Kind == "compose.register" || draft.Kind == "compose.attach" {
		if !projectName.MatchString(v["name"]) {
			return o, fmt.Errorf("Compose project name must use lowercase letters, digits, '-' or '_'")
		}
		directory, err := localDirectory(v["directory"])
		if err == nil && directory != v["directory"] {
			return o, fmt.Errorf("Compose directory must be clean, absolute and have no symlink parents")
		}
		if err != nil {
			return o, err
		}
		files, err := jsonArgs(v["files"], "Compose files")
		if err != nil {
			return o, err
		}
		if len(files) == 0 || len(files) > 16 {
			return o, fmt.Errorf("select 1–16 explicit Compose files")
		}
		for i, f := range files {
			if !filepath.IsAbs(f) {
				files[i] = filepath.Join(directory, f)
			}
		}
		p = ComposeProject{Name: v["name"], Directory: directory, Files: files, Endpoint: d.Endpoint.Identity(), Registered: true}
	} else {
		r := draft.Resource
		if r.Kind != Compose || r.Project == nil || r.Key == "" || r.Name != r.Project.Name || r.Target != r.Project.Name {
			return o, fmt.Errorf("select an unchanged Compose project")
		}
		p = *r.Project
		p.Files = append([]string{}, r.Project.Files...)
		if p.Endpoint != d.Endpoint.Identity() {
			return o, fmt.Errorf("Compose project belongs to another endpoint")
		}
	}
	if draft.Kind != "compose.local.attach" && draft.Kind != "compose.register" && draft.Kind != "compose.attach" {
		if err := d.validateComposeBinding(ctx, p); err != nil {
			return o, err
		}
	}
	if validateProjectMetadata(p) != nil || !projectAvailable(p) {
		return o, fmt.Errorf("Compose files unavailable locally; Source → Attach existing local files (remote paths are not copied)")
	}
	for _, f := range p.Files {
		root, _, err := openEditorRoot(f)
		if err != nil {
			return o, err
		}
		info, err := root.Lstat(filepath.Base(f))
		root.Close()
		if err != nil || !info.Mode().IsRegular() || info.Size() > ComposeFileLimit {
			return o, fmt.Errorf("Compose source must be an existing regular non-symlink file ≤256 KiB: %s", f)
		}
		guard, err := captureSource(ctx, f)
		if err != nil {
			return o, err
		}
		o.Sources = append(o.Sources, guard)
	}
	if draft.Kind == "compose.local.attach" {
		if err := d.requireUnusedComposeName(ctx, p.Name); err != nil {
			return o, err
		}
	}
	o.Project = &p
	store, err := d.registry()
	if err != nil {
		return o, err
	}
	o.RegistryState, err = registryState(store)
	if err != nil {
		return o, err
	}
	o.Preview = []string{"Project: " + p.Name, "Local directory: " + p.Directory, "Compose files: " + strings.Join(p.Files, ", "), "Source files rechecked before execution; .env contents are never read/stored by dockdock."}
	if draft.Kind == "compose.local.attach" || draft.Kind == "compose.register" || draft.Kind == "compose.attach" {
		o.Preview = append(o.Preview, "Persist name/path metadata only; no Docker resources are changed.")
		return o, nil
	}
	o.Args = []string{"compose", "--project-directory", p.Directory, "-p", p.Name}
	for _, f := range p.Files {
		o.Args = append(o.Args, "-f", f)
	}
	switch draft.Kind {
	case "compose.up":
		o.Args = append(o.Args, "up", "--detach", "--no-build", "--pull", "missing")
		o.Budget = 10 * time.Minute
		o.Preview = append(o.Preview, "Up is detached and pulls images only when they are missing locally; it does not build. Use Compose Pull or Build explicitly to update an existing image.")
	case "compose.down":
		o.Args = append(o.Args, "down", "--timeout", "10")
		o.Destructive = true
		o.ConfirmName = p.Name
		o.Preview = append(o.Preview, "Stops/removes this project's containers/networks. Keeps volumes/images/orphans and registration.")
	case "compose.start":
		o.Args = append(o.Args, "start")
	case "compose.stop", "compose.restart":
		o.Args = append(o.Args, strings.TrimPrefix(draft.Kind, "compose."), "--timeout", "10")
	case "compose.pull":
		o.Args = append(o.Args, "pull")
		o.Budget = 10 * time.Minute
		o.Preview = append(o.Preview, "Contacts registries using existing Docker credentials.")
	case "compose.build":
		o.Args = append(o.Args, "--progress", "plain", "build")
		o.Budget = 20 * time.Minute
		o.Preview = append(o.Preview, "Executes build steps and may download base images; output may contain secrets.")
	case "compose.ps":
		o.Args = append(o.Args, "ps", "--all", "--format", "json")
		o.ReadOnly = true
	case "compose.logs":
		o.Args = append(o.Args, "logs", "--no-color", "--tail", "200", "--timestamps")
		o.ReadOnly = true
		o.Preview = append(o.Preview, "Logs may contain application secrets; output not persisted.")
	case "compose.exec":
		if err = atom(v["service"], "Compose service"); err != nil {
			return o, err
		}
		argv, err := jsonArgs(v["argv"], "service exec argv")
		if err != nil {
			return o, err
		}
		if len(argv) == 0 || argv[0] == "" {
			return o, fmt.Errorf("service exec requires command argv")
		}
		o.Args = append(o.Args, "exec")
		for _, key := range []string{"user", "workdir"} {
			if v[key] != "" {
				if safetext.OneLine(v[key]) != v[key] {
					return o, fmt.Errorf("invalid %s", key)
				}
				o.Args = append(o.Args, "--"+key, v[key])
			}
		}
		o.Args = append(o.Args, "--", v["service"])
		o.Args = append(o.Args, argv...)
		o.Interactive = true
		o.Preview = append(o.Preview, "Service: "+v["service"], fmt.Sprintf("INTERACTIVE container argv: %q", argv), "Compose default replica; chosen shell runs INSIDE the service container.")
	default:
		return o, fmt.Errorf("unsupported Compose operation")
	}
	return o, nil
}

func composePSOutput(data []byte) (string, error) {
	if len(data) > OutputLimit {
		return "", ErrOutputLimit
	}
	trim := strings.TrimSpace(string(data))
	if trim == "" {
		return "No service containers", nil
	}
	records := []json.RawMessage{}
	if strings.HasPrefix(trim, "[") {
		if err := json.Unmarshal(data, &records); err != nil {
			return "", err
		}
	} else {
		dec := json.NewDecoder(strings.NewReader(trim))
		for dec.More() {
			var row json.RawMessage
			if err := dec.Decode(&row); err != nil {
				return "", err
			}
			records = append(records, row)
		}
	}
	var lines []string
	for _, row := range records {
		text, err := whitelistJSON(row, []string{"Name", "Service", "State", "Status", "Health", "ExitCode"})
		if err != nil {
			return "", err
		}
		lines = append(lines, text)
	}
	if len(lines) == 0 {
		return "No service containers", nil
	}
	return strings.Join(lines, "\n\n"), nil
}
