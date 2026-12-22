package docker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"dockdock/internal/safetext"
	"github.com/moby/moby/client"
)

type identityGuard struct{ Kind, Target, ID string }

var dockerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func atom(value, label string) error {
	if value == "" || strings.HasPrefix(value, "-") || len(value) > 8192 || safetext.OneLine(value) != value || strings.ContainsAny(value, " 	") {
		return fmt.Errorf("%s must be a non-empty, control-free value, not an option", label)
	}
	return nil
}

func name(value, label string) error {
	if !dockerName.MatchString(value) || len(value) > 255 {
		return fmt.Errorf("invalid %s (letters, digits, '.', '_' and '-' only)", label)
	}
	return nil
}

func jsonArgs(value, label string) ([]string, error) {
	if value == "" {
		return []string{}, nil
	}
	if len(value) > 16384 {
		return nil, fmt.Errorf("%s too large", label)
	}
	var args []string
	if err := json.Unmarshal([]byte(value), &args); err != nil {
		return nil, fmt.Errorf("%s must be a JSON array of strings: %w", label, err)
	}
	if args == nil {
		return nil, fmt.Errorf("%s must be a JSON array, not null", label)
	}
	if len(args) > 128 {
		return nil, fmt.Errorf("%s has too many entries", label)
	}
	for _, a := range args {
		if len(a) > 8192 || safetext.OneLine(a) != a {
			return nil, fmt.Errorf("%s contains terminal/control characters", label)
		}
	}
	return args, nil
}

func operationSeal(o Operation) [32]byte {
	copy := o
	copy.seal = [32]byte{}
	b, _ := json.Marshal(copy)
	return sha256.Sum256(b)
}

func (d Docker) binding(ctx context.Context, kind, target string) (identityGuard, error) {
	if _, production := d.Exec.(Process); production {
		if err := d.verify(ctx); err != nil {
			return identityGuard{}, err
		}
		s, release, err := d.sdkClient()
		if err != nil {
			return identityGuard{}, err
		}
		defer release()
		var id string
		switch kind {
		case "container":
			v, e := s.client.ContainerInspect(ctx, target, client.ContainerInspectOptions{})
			if e != nil {
				return identityGuard{}, e
			}
			id = v.Container.ID
		case "image":
			v, e := s.client.ImageInspect(ctx, target)
			if e != nil {
				return identityGuard{}, e
			}
			id = v.ID
		default:
			return identityGuard{}, fmt.Errorf("unsupported identity guard %s", kind)
		}
		if id == "" {
			return identityGuard{}, fmt.Errorf("cannot resolve stable %s identity", kind)
		}
		return identityGuard{kind, target, id}, nil
	}
	b, err := d.run(ctx, kind, "inspect", "--format", "{{json .Id}}", "--", target)
	if err != nil {
		return identityGuard{}, err
	}
	var id string
	if err = json.Unmarshal(b, &id); err != nil || id == "" {
		return identityGuard{}, fmt.Errorf("cannot resolve stable %s identity", kind)
	}
	return identityGuard{kind, target, id}, nil
}

func (d Docker) Prepare(ctx context.Context, draft Draft) (Operation, error) {
	draft = CloneDraft(draft)
	o := Operation{Draft: draft, Budget: 30 * time.Second}
	if draft.Endpoint != d.Endpoint.Identity() {
		return o, fmt.Errorf("operation endpoint mismatch")
	}
	v := draft.Values
	r := draft.Resource
	var err error
	switch draft.Kind {
	case "builder.cache.prune":
		builder, resolveErr := resolveBuildxBuilder(ctx, d.Exec, d.Endpoint)
		if resolveErr != nil {
			return o, fmt.Errorf("cannot determine selected Buildx builder: %w", resolveErr)
		}
		o.Args = []string{"buildx", "prune", "--builder=" + builder, "--force"}
		o.Budget = 2 * time.Minute
		o.Destructive = true
		o.Preview = []string{fmt.Sprintf("Prune Buildx's default dangling-cache scope for builder %q.", builder), "In-use records are not reclaimable; --all is not set, so internal/frontend images are excluded.", "Images, containers, volumes, and networks are not pruned."}
	case "compose.unregister", "compose.create", "compose.local.attach", "compose.attach", "compose.register", "compose.up", "compose.down", "compose.start", "compose.stop", "compose.restart", "compose.pull", "compose.build", "compose.ps", "compose.logs", "compose.exec":
		o, err = d.prepareCompose(ctx, draft)
		if err != nil {
			return o, err
		}
	case "container.pause", "container.unpause", "container.rename", "container.exec":
		if err = resourceTarget(r, Containers); err != nil {
			return o, err
		}
		verb := strings.TrimPrefix(draft.Kind, "container.")
		o.Args = []string{"container", verb}
		if verb == "exec" {
			argv, e := jsonArgs(v["argv"], "exec argv")
			if e != nil {
				return o, e
			}
			if len(argv) == 0 || argv[0] == "" {
				return o, fmt.Errorf("exec requires a command argv array")
			}
			o.Args = append(o.Args, "--interactive", "--tty")
			for _, key := range []string{"user", "workdir"} {
				if v[key] != "" {
					if safetext.OneLine(v[key]) != v[key] || strings.ContainsRune(v[key], 0) {
						return o, fmt.Errorf("invalid %s", key)
					}
					o.Args = append(o.Args, "--"+key, v[key])
				}
			}
			o.Args = append(o.Args, "--", r.ID)
			o.Args = append(o.Args, argv...)
			o.Interactive = true
			o.Preview = []string{fmt.Sprintf("INTERACTIVE container command: %q", argv), "User: " + v["user"] + " · workdir: " + v["workdir"], "A chosen shell runs INSIDE the container, never on the host.", "TUI suspends until the session exits."}
		} else {
			o.Args = append(o.Args, "--", r.ID)
			if verb == "rename" {
				if err = name(v["name"], "new container name"); err != nil {
					return o, err
				}
				o.Args = append(o.Args, v["name"])
			}
			o.Preview = []string{verb + " container " + r.Name, "New name: " + v["name"]}
		}
	case "container.create", "container.run":
		if err = atom(v["image"], "image"); err != nil {
			return o, err
		}
		if v["name"] != "" {
			if err = name(v["name"], "container name"); err != nil {
				return o, err
			}
		}
		argv, e := jsonArgs(v["argv"], "command argv")
		if e != nil {
			return o, e
		}
		ports, e := jsonArgs(v["ports"], "ports")
		if e != nil {
			return o, e
		}
		env, e := jsonArgs(v["env"], "environment")
		if e != nil {
			return o, e
		}
		mounts, e := jsonArgs(v["mounts"], "mounts")
		if e != nil {
			return o, e
		}
		if _, e = parseSDKMounts(mounts); e != nil {
			return o, e
		}
		verb := "create"
		if draft.Kind == "container.run" {
			verb = "run"
		}
		o.Args = []string{"container", verb}
		if verb == "run" {
			o.Args = append(o.Args, "--detach")
		}
		o.Args = append(o.Args, "--pull", "never")
		if v["name"] != "" {
			o.Args = append(o.Args, "--name", v["name"])
		}
		for _, port := range ports {
			if err = atom(port, "port mapping"); err != nil {
				return o, err
			}
			o.Args = append(o.Args, "--publish", port)
		}
		for _, entry := range env {
			k, _, ok := strings.Cut(entry, "=")
			if !ok || !envName.MatchString(k) {
				return o, fmt.Errorf("environment entries must be KEY=value")
			}
			o.Args = append(o.Args, "--env", entry)
		}
		for _, mount := range mounts {
			if !strings.Contains(mount, "=") || strings.HasPrefix(mount, "-") {
				return o, fmt.Errorf("mounts use Docker --mount key=value syntax")
			}
			o.Args = append(o.Args, "--mount", mount)
		}
		o.Args = append(o.Args, "--", v["image"])
		o.Args = append(o.Args, argv...)
		guard, e := d.binding(ctx, "image", v["image"])
		if e != nil {
			return o, fmt.Errorf("local image required (pull explicitly first): %w", e)
		}
		o.Guards = append(o.Guards, guard)
		o.Preview = []string{"Image: " + v["image"], "Name: " + v["name"], fmt.Sprintf("Command argv: %q", argv), fmt.Sprintf("Ports: %q · mounts: %q", ports, mounts), fmt.Sprintf("Environment: %d entries (values redacted; not persisted)", len(env)), "Never pulls implicitly; detached when running."}
	case "image.pull":
		if err = atom(v["reference"], "image reference"); err != nil {
			return o, err
		}
		o.Args = []string{"image", "pull", "--", v["reference"]}
		o.Budget = 10 * time.Minute
		o.Preview = []string{"Pull reference: " + v["reference"], "Contacts the registry using existing Docker authentication."}
	case "image.push", "image.tag", "image.history":
		if err = resourceTarget(r, Images); err != nil {
			return o, err
		}
		g, e := d.binding(ctx, "image", r.Target)
		if e != nil {
			return o, e
		}
		if g.ID != r.ID {
			return o, fmt.Errorf("selected image reference changed; refresh first")
		}
		o.Guards = append(o.Guards, g)
		switch draft.Kind {
		case "image.push":
			if strings.HasPrefix(r.Target, "sha256:") || strings.Contains(r.Target, "@") {
				return o, fmt.Errorf("select a tagged repository reference to push")
			}
			o.Args = []string{"image", "push", "--", r.Target}
			o.Budget = 10 * time.Minute
			o.Preview = []string{"Push exact reference: " + r.Target, "Contacts the registry using existing Docker authentication."}
		case "image.tag":
			if err = atom(v["reference"], "new image reference"); err != nil {
				return o, err
			}
			o.Args = []string{"image", "tag", "--", r.Target, v["reference"]}
			o.Preview = []string{"Tag: " + r.Target + " → " + v["reference"]}
		case "image.history":
			o.ReadOnly = true
			o.Args = []string{"image", "history", "--no-trunc", "--format", `{"ID":{{json .ID}},"CreatedAt":{{json .CreatedAt}},"Size":{{json .Size}}}`, "--", r.Target}
		}
	case "image.build":
		directory, e := localDirectory(v["directory"])
		if e != nil {
			return o, e
		}
		if err = atom(v["tag"], "image tag"); err != nil {
			return o, err
		}
		dockerfile := v["dockerfile"]
		if dockerfile == "" {
			dockerfile = "Dockerfile"
		}
		if !filepath.IsAbs(dockerfile) {
			dockerfile = filepath.Join(directory, dockerfile)
		}
		if safetext.OneLine(dockerfile) != dockerfile {
			return o, fmt.Errorf("invalid Dockerfile path")
		}
		g, e := captureSource(ctx, directory)
		if e != nil {
			return o, e
		}
		f, e := captureSource(ctx, dockerfile)
		if e != nil {
			return o, e
		}
		// Seal execution values to the exact sources approved below, not the
		// caller's directory alias (which may later be retargeted).
		v["directory"], v["dockerfile"] = directory, dockerfile
		o.Sources = []sourceGuard{g, f}
		o.Args = []string{"image", "build", "--progress", "plain", "--tag", v["tag"], "--file", dockerfile, "--", directory}
		o.Budget = 20 * time.Minute
		o.Preview = []string{"Build context: " + directory, "Dockerfile: " + dockerfile, "Tag: " + v["tag"], "May download base images / execute Dockerfile build steps.", "Build output is opt-in and may contain secrets."}
	case "volume.create":
		if err = name(v["name"], "volume name"); err != nil {
			return o, err
		}
		driver := v["driver"]
		if driver == "" {
			driver = "local"
		}
		if err = atom(driver, "volume driver"); err != nil {
			return o, err
		}
		options, e := jsonArgs(v["options"], "driver options")
		if e != nil {
			return o, e
		}
		o.Args = []string{"volume", "create", "--driver", driver}
		for _, opt := range options {
			k, _, ok := strings.Cut(opt, "=")
			if !ok || k == "" || strings.HasPrefix(k, "-") {
				return o, fmt.Errorf("driver options must be key=value")
			}
			o.Args = append(o.Args, "--opt", opt)
		}
		o.Args = append(o.Args, "--", v["name"])
		o.Preview = []string{"Create volume: " + v["name"], "Driver: " + driver, fmt.Sprintf("Driver options: %d entries (values redacted)", len(options))}
	case "network.create":
		if err = name(v["name"], "network name"); err != nil {
			return o, err
		}
		driver := v["driver"]
		if driver == "" {
			driver = "bridge"
		}
		if err = atom(driver, "network driver"); err != nil {
			return o, err
		}
		o.Args = []string{"network", "create", "--driver", driver}
		if v["subnet"] != "" {
			if _, _, e := net.ParseCIDR(v["subnet"]); e != nil {
				return o, fmt.Errorf("subnet must be valid CIDR")
			}
			o.Args = append(o.Args, "--subnet", v["subnet"])
		}
		if v["gateway"] != "" {
			if net.ParseIP(v["gateway"]) == nil {
				return o, fmt.Errorf("gateway must be a valid IP")
			}
			o.Args = append(o.Args, "--gateway", v["gateway"])
		}
		if v["internal"] == "true" {
			o.Args = append(o.Args, "--internal")
		}
		o.Args = append(o.Args, "--", v["name"])
		o.Preview = []string{"Create network: " + v["name"], "Driver: " + driver, "Subnet: " + v["subnet"] + " · gateway: " + v["gateway"], "Internal: " + v["internal"]}
	case "network.connect", "network.disconnect":
		if err = resourceTarget(r, Networks); err != nil {
			return o, err
		}
		if err = atom(v["container"], "container"); err != nil {
			return o, err
		}
		g, e := d.binding(ctx, "container", v["container"])
		if e != nil {
			return o, e
		}
		o.Guards = append(o.Guards, g)
		verb := strings.TrimPrefix(draft.Kind, "network.")
		o.Args = []string{"network", verb, "--", r.ID, g.ID}
		o.Preview = []string{verb + " network: " + r.Name, "Container: " + v["container"] + " · stable ID: " + g.ID, "No force; daemon in-use checks remain authoritative."}
	default:
		return o, fmt.Errorf("unsupported operation %q", draft.Kind)
	}
	o.seal = operationSeal(o)
	return o, nil
}

func resourceTarget(r Resource, kind Section) error {
	if r.Kind != kind || r.ID == "" || r.Key == "" || r.Target == "" || safetext.OneLine(r.Target) != r.Target || safetext.OneLine(r.Name) != r.Name {
		return fmt.Errorf("missing/unsafe selected resource")
	}
	if kind != Images && r.Target != r.ID {
		return fmt.Errorf("selected target is not a stable resource ID")
	}
	return nil
}

func (d Docker) operationExecutor(o Operation) Executor {
	p, ok := d.Exec.(Process)
	if !ok || !strings.HasPrefix(o.Draft.Kind, "compose.") {
		return d.Exec
	}
	env := []string{}
	for _, entry := range p.Env {
		if !strings.HasPrefix(entry, "COMPOSE_REMOVE_ORPHANS=") {
			env = append(env, entry)
		}
	}
	p.Env = append(env, "COMPOSE_REMOVE_ORPHANS=false")
	return p
}

func (d Docker) Interactive(ctx context.Context, o Operation) (*exec.Cmd, error) {
	if !o.Interactive {
		return nil, fmt.Errorf("not an interactive operation")
	}
	if err := d.validateOperation(ctx, o); err != nil {
		return nil, err
	}
	p, ok := d.operationExecutor(o).(Process)
	if !ok {
		return nil, fmt.Errorf("interactive process boundary unavailable")
	}
	cmd := exec.CommandContext(ctx, p.Path, append(d.Endpoint.Args(), o.Args...)...)
	cmd.Env = append([]string{}, p.Env...)
	cmd.WaitDelay = 200 * time.Millisecond
	return cmd, nil
}

func capturedBuildxPruneBuilder(o Operation) (string, error) {
	if o.Draft.Kind != "builder.cache.prune" || len(o.Args) != 4 ||
		o.Args[0] != "buildx" || o.Args[1] != "prune" ||
		!strings.HasPrefix(o.Args[2], "--builder=") || o.Args[3] != "--force" {
		return "", fmt.Errorf("invalid captured Buildx prune operation")
	}
	builder := strings.TrimPrefix(o.Args[2], "--builder=")
	if atom(builder, "Buildx builder name") != nil {
		return "", fmt.Errorf("invalid captured Buildx builder name")
	}
	return builder, nil
}

func (d Docker) validateOperation(ctx context.Context, o Operation) error {
	if o.Draft.Endpoint != d.Endpoint.Identity() {
		return fmt.Errorf("operation endpoint mismatch")
	}
	if o.seal != operationSeal(o) {
		return fmt.Errorf("captured operation changed; confirm again")
	}
	if err := d.verify(ctx); err != nil {
		return err
	}
	if o.Draft.Kind == "compose.local.attach" && d.Endpoint.Remote() {
		if o.Project == nil || o.Project.SourceScope != ComposeSourceServer || o.Project.Endpoint != d.Endpoint.Identity() || len(o.ServerProof) == 0 || o.RegistryState == "" {
			return fmt.Errorf("missing captured on-server Attach authority")
		}
		return nil // executeServerAttach checks the server proof and registry without opening local paths.
	}
	if o.Draft.Kind == "builder.cache.prune" {
		captured, err := capturedBuildxPruneBuilder(o)
		if err != nil {
			return err
		}
		selected, err := resolveBuildxBuilder(ctx, d.Exec, d.Endpoint)
		if err != nil {
			return fmt.Errorf("cannot revalidate selected Buildx builder: %w", err)
		}
		if selected != captured {
			return fmt.Errorf("selected Buildx builder changed since confirmation; review again")
		}
	}

	if o.Project != nil && o.Draft.Kind != "compose.unregister" && o.Draft.Kind != "compose.create" && o.Draft.Kind != "compose.register" && o.Draft.Kind != "compose.local.attach" {
		captured := o.Project
		if o.Draft.Kind == "compose.attach" {
			captured = o.Draft.Resource.Project
		}
		if captured == nil {
			return fmt.Errorf("missing captured source mapping")
		}
		if err := d.validateComposeSelection(ctx, *captured, o.Draft.Kind != "compose.attach"); err != nil {
			return err
		}
	}
	if o.Draft.Kind == "compose.local.attach" || o.Draft.Kind == "compose.create" {
		if err := d.requireUnusedComposeName(ctx, o.Project.Name); err != nil {
			return err
		}
	}
	// Source authority must precede even pathname availability checks on remote
	// projects. Explicit Attach/Create inputs have their own approved capability.
	if o.Project != nil && o.Draft.Kind != "compose.create" && o.Draft.Kind != "compose.unregister" {
		directory, err := localDirectory(o.Project.Directory)
		if err != nil || directory != o.Project.Directory {
			return fmt.Errorf("Compose project directory changed/unavailable or symlink; review again")
		}
	}
	for _, s := range o.Sources {
		if o.Project != nil {
			root, _, err := openEditorRoot(s.Path)
			if err != nil {
				return err
			}
			root.Close()
		}
		digest, err := sourceDigest(ctx, s.Path)
		if err != nil {
			return err
		}
		if digest != s.Digest {
			return fmt.Errorf("local source changed since confirmation; review again")
		}
	}
	if o.RegistryState != "" {
		store, err := d.registry()
		if err != nil {
			return err
		}
		state, err := registryState(store)
		if err != nil {
			return err
		}
		if state != o.RegistryState {
			return fmt.Errorf("Compose registrations changed since confirmation; review again")
		}
	}
	for _, g := range o.Guards {
		current, err := d.binding(ctx, g.Kind, g.Target)
		if err != nil {
			return err
		}
		if current.ID != g.ID {
			return fmt.Errorf("%s identity changed since confirmation", g.Kind)
		}
	}
	return nil
}

func (d Docker) Execute(ctx context.Context, o Operation) (string, error) {
	if o.Draft.Kind == "compose.local.attach" && d.Endpoint.Remote() {
		return d.executeServerAttach(ctx, o)
	}
	if o.Draft.Kind == "compose.create" {
		return "", fmt.Errorf("Create requires the approved unsaved editor draft; use explicit Save")
	}
	if _, production := d.Exec.(Process); production && !strings.HasPrefix(o.Draft.Kind, "compose.") && o.Draft.Kind != "builder.cache.prune" {
		if o.Budget > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, o.Budget)
			defer cancel()
		}
		if err := d.validateOperation(ctx, o); err != nil {
			return "", err
		}
		s, release, err := d.sdkClient()
		if err != nil {
			return "", err
		}
		defer release()
		dispatch := sdkDispatcher{adapter: s, validate: d.validateOperation, invalidate: d.InvalidateReadCache, resolve: resolveSDKRegistryAuth}
		result, handled, err := dispatch.execute(ctx, o)
		if !handled {
			return "", fmt.Errorf("SDK operation %q not yet supported", o.Draft.Kind)
		}
		return result, err
	}
	if err := d.validateOperation(ctx, o); err != nil {
		return "", err
	}
	if o.Draft.Kind == "compose.unregister" {
		store, err := d.registry()
		if err != nil {
			return "", err
		}
		if o.Project == nil {
			return "", fmt.Errorf("missing captured registration")
		}
		if err = store.RemoveExact(ctx, *o.Project, o.RegistryState); err != nil {
			return "", err
		}
		d.InvalidateReadCache()
		return "Unregistered " + o.Project.Name + "; metadata only. Files/resources/volumes unchanged; Docker-discovered projects can remain visible.", nil
	}
	if o.Draft.Kind == "compose.local.attach" || o.Draft.Kind == "compose.register" || o.Draft.Kind == "compose.attach" {
		store, err := d.registry()
		if err != nil {
			return "", err
		}
		if o.Project == nil {
			return "", fmt.Errorf("missing captured project")
		}
		if err = store.registerApproved(ctx, *o.Project, o.RegistryState, o.Draft.Kind == "compose.local.attach"); err != nil {
			return "", err
		}
		d.InvalidateReadCache()
		return "Associated existing files with " + o.Project.Name + "; no Docker project created", nil
	}
	var b []byte
	var err error
	limit := OutputLimit
	if o.Draft.Kind == "compose.logs" {
		limit = LogLimit
	}
	if err = d.verify(ctx); err != nil {
		return "", err
	}
	executor := d.operationExecutor(o)
	if runner, ok := executor.(interface {
		RunWithBudget(context.Context, time.Duration, int, bool, ...string) ([]byte, error)
	}); ok {
		b, err = runner.RunWithBudget(ctx, o.Budget, limit, true, append(d.Endpoint.Args(), o.Args...)...)
	} else {
		b, err = executor.Run(ctx, append(d.Endpoint.Args(), o.Args...)...)
	}
	if err != nil {
		return "", err
	}
	if len(b) > limit {
		return "", ErrOutputLimit
	}
	if o.Draft.Kind == "compose.ps" {
		return composePSOutput(b)
	}
	if o.Draft.Kind == "compose.logs" {
		lines := strings.Split(strings.TrimSuffix(safetext.Safe(string(b)), "\n"), "\n")
		if len(lines) > 200 {
			lines = lines[len(lines)-200:]
		}
		return strings.Join(lines, "\n"), nil
	}
	return safetext.Safe(string(b)), nil
}
