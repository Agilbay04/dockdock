package docker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// RemoteTarget is the OpenSSH target of the pinned SSH Docker connection. The
// remote channel runs over exactly this target, never an invented one.
type RemoteTarget struct {
	Name             string // captured Docker context name
	Identity         string // captured definition identity
	User, Host, Port string
}

// RemoteTarget resolves the pinned SSH endpoint of the session. Local or
// override endpoints never get a remote channel.
func (d Docker) RemoteTarget() (RemoteTarget, error) {
	if d.Endpoint.Context == "" || !d.Endpoint.Remote() {
		return RemoteTarget{}, fmt.Errorf("remote Compose requires a pinned SSH connection")
	}
	addr := d.Endpoint.executionAddress
	if addr == "" {
		addr = d.Endpoint.address
	}
	in, ok := SSHAddressFields(addr)
	if !ok {
		return RemoteTarget{}, fmt.Errorf("remote Compose requires a plain SSH endpoint")
	}
	return RemoteTarget{Name: d.Endpoint.Context, Identity: d.Endpoint.Identity(), User: in.User, Host: in.Host, Port: in.Port}, nil
}

// After RemoteTarget validation, use this copy for authority reads. Keep
// inspecting the context fingerprint, but do not let a replace-and-restore
// of the named definition retarget a daemon list between checks.
func (d Docker) pinRemoteComposeDiscovery() Docker {
	if d.Endpoint.executionAddress == "" {
		d.Endpoint.executionAddress = d.Endpoint.address
	}
	return d
}

// remotePathToken accepts one strict literal absolute path token: letters,
// digits, '.', '_', '+', '-' and '/'. Quotes, spaces, shell metacharacters,
// control characters and Unicode can never appear.
var remotePathToken = regexp.MustCompile(`^/[A-Za-z0-9._+/-]+$`)

// validateRemotePath is pure and fails closed. Remote paths are JSON data
// to the fixed helper and quoted tokens to the remote Compose command; they
// never become unquoted remote-shell syntax.
func validateRemotePath(p string) (string, error) {
	if p == "" || len(p) > 512 || !remotePathToken.MatchString(p) || strings.Contains(p, "//") || strings.HasSuffix(p, "/") {
		return "", fmt.Errorf("unsafe remote path")
	}
	for _, seg := range strings.Split(p, "/")[1:] {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, "-") {
			return "", fmt.Errorf("unsafe remote path")
		}
	}
	return p, nil
}

// RemoteSource is a captured SSH source capability. No source bytes are stored
// in client files. SSH runs the fixed POSIX/Python helper, not SFTP batch syntax.
type RemoteSource struct {
	Name      string
	Target    RemoteTarget
	Directory string
	Files     []string
	exec      Executor
	discover  func(context.Context) (state string, err error)
	mu        sync.Mutex
	versions  map[string]json.RawMessage
	capture   *remoteCapture
}

const remoteSourceLimit = 2 * 1024 * 1024

type RemoteFile struct {
	Path, Content, Digest string
	version               json.RawMessage
}

type remoteCapture struct {
	name      string
	target    RemoteTarget
	directory string
	files     []string
}

func (s *RemoteSource) sealCapture() {
	s.capture = &remoteCapture{name: s.Name, target: s.Target, directory: s.Directory, files: append([]string{}, s.Files...)}
}
func (s *RemoteSource) captured() bool {
	c := s.capture
	if c == nil || s.Name != c.name || s.Target != c.target || s.Directory != c.directory || len(s.Files) != len(c.files) {
		return false
	}
	for i, f := range s.Files {
		if f != c.files[i] {
			return false
		}
	}
	return true
}

type remoteDocumentCapture struct {
	project    ComposeProject
	index      int
	path       string
	textDigest [32]byte
}

// revalidateProject re-checks the captured endpoint identity/name and every
// captured remote path immediately before any transfer or exec. Use that same
// fresh discovery for lifecycle eligibility, not the displayed row or cache.
func (s *RemoteSource) revalidateProject(ctx context.Context, verb string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.captured() || s.Target.Name == "" || s.Target.Identity == "" || s.exec == nil {
		return fmt.Errorf("remote source capture unavailable")
	}
	var state string
	if s.discover != nil {
		var err error
		if state, err = s.discover(ctx); err != nil {
			// Generic: never echo executor or endpoint details.
			return fmt.Errorf("remote source authority changed/unavailable; refresh Connections and Source")
		}
	}
	dir, err := validateRemotePath(s.Directory)
	if err != nil {
		return fmt.Errorf("remote project directory unavailable")
	}
	if s.Name == "" || !projectName.MatchString(s.Name) {
		return fmt.Errorf("remote project name unavailable")
	}
	if len(s.Files) == 0 || len(s.Files) > 16 {
		return fmt.Errorf("remote project file list unavailable")
	}
	for _, f := range s.Files {
		if _, err := validateRemotePath(f); err != nil {
			return fmt.Errorf("remote project file list unavailable")
		}
		if !strings.HasPrefix(f, dir+"/") {
			return fmt.Errorf("path is outside the captured project directory")
		}
	}
	if reason := ComposeLifecycleUnavailable(verb, state); reason != "" {
		return fmt.Errorf("remote Compose %s unavailable: %s", verb, reason)
	}
	return ctx.Err()
}

// revalidate additionally pins one literal path to the captured file list.
func (s *RemoteSource) revalidate(ctx context.Context, p string) error {
	if err := s.revalidateProject(ctx, ""); err != nil {
		return err
	}
	if _, err := validateRemotePath(p); err != nil {
		return err
	}
	if !strings.HasPrefix(p, s.Directory+"/") {
		return fmt.Errorf("path is outside the captured project directory")
	}
	allowed := false
	for _, f := range s.Files {
		if f == p {
			allowed = true
		}
	}
	if !allowed {
		return fmt.Errorf("path is not part of the captured project files")
	}
	return nil
}

func (s *RemoteSource) Fetch(parent context.Context) ([]RemoteFile, error) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	if err := s.revalidateProject(ctx, ""); err != nil {
		return nil, err
	}
	out := []RemoteFile{}
	for _, p := range s.Files {
		f, e := s.fetchFile(ctx, p)
		if e != nil {
			return nil, e
		}
		out = append(out, f)
	}
	return out, nil
}

func (s *RemoteSource) fetchFile(ctx context.Context, p string) (RemoteFile, error) {
	if e := s.revalidate(ctx, p); e != nil {
		return RemoteFile{}, e
	}
	reply, e := s.helper(ctx, map[string]any{"op": "read", "path": p})
	if e != nil {
		return RemoteFile{}, e
	}
	if !utf8.Valid(reply.Content) || len(reply.Version) == 0 {
		return RemoteFile{}, fmt.Errorf("remote source unavailable")
	}
	s.mu.Lock()
	if s.versions == nil {
		s.versions = map[string]json.RawMessage{}
	}
	s.versions[p] = append(json.RawMessage{}, reply.Version...)
	s.mu.Unlock()
	sum := sha256.Sum256(reply.Content)
	return RemoteFile{Path: p, Content: string(reply.Content), Digest: fmt.Sprintf("%x", sum), version: reply.Version}, nil
}

// Save requires an opened version. It never creates absent source files.
func (s *RemoteSource) Save(ctx context.Context, p string, content []byte) error {
	s.mu.Lock()
	version := append(json.RawMessage{}, s.versions[p]...)
	s.mu.Unlock()
	_, e := s.saveVersion(ctx, p, content, version)
	return e
}

func (s *RemoteSource) saveVersion(parent context.Context, p string, content []byte, version json.RawMessage) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	if e := s.revalidate(ctx, p); e != nil {
		return nil, e
	}
	if len(version) == 0 || len(content) > remoteSourceLimit || !utf8.Valid(content) {
		return nil, fmt.Errorf("remote editor version/text invalid; reopen source")
	}
	reply, e := s.helper(ctx, map[string]any{"op": "save", "path": p, "content": content, "version": version})
	if e != nil {
		const message = "remote Save failed or publication uncertain; unsaved text retained; reopen source and inspect any server .dockdock-backup-* files before retrying"
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", message, ctx.Err())
		}
		return nil, fmt.Errorf("%s", message)
	}
	s.mu.Lock()
	if s.versions == nil {
		s.versions = map[string]json.RawMessage{}
	}
	s.versions[p] = append(json.RawMessage{}, reply.Version...)
	s.mu.Unlock()
	return reply.Version, nil
}

// remoteComposeVerbs is the complete fixed verb set of this version. Nothing
// else can reach the ssh exec channel.
var remoteComposeVerbs = map[string][]string{
	"up":      {"up", "--detach", "--no-build", "--pull", "missing", "--remove-orphans=false"},
	"down":    {"down", "--timeout", "10", "--remove-orphans=false"},
	"start":   {"start"},
	"stop":    {"stop", "--timeout", "10"},
	"restart": {"restart", "--timeout", "10"},
	"ps":      {"ps", "--all", "--format", "json"},
	"logs":    {"logs", "--no-color", "--tail", "200", "--timestamps"},
}

// ExecCompose runs one fixed Compose verb on the server over ssh exec as
// a safely quoted remote command for the captured directory and files.
// Free-form commands can never reach the channel.
func (s *RemoteSource) ExecCompose(parent context.Context, verb string) (string, error) {
	extra, ok := remoteComposeVerbs[verb]
	if !ok {
		return "", fmt.Errorf("unsupported remote Compose verb")
	}
	budget := 2 * time.Minute
	if verb == "up" {
		budget = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	if err := s.revalidateProject(ctx, verb); err != nil {
		return "", err
	}
	tokens := []string{"docker", "compose", "--project-directory", s.Directory, "-p", s.Name}
	for _, f := range s.Files {
		tokens = append(tokens, "-f", f)
	}
	tokens = append(tokens, extra...)
	if verb == "up" || verb == "down" {
		// Compose versions differ in when they consult the environment and
		// whether an explicit flag overrides it. Pin both to false.
		tokens = append([]string{"env", "COMPOSE_REMOVE_ORPHANS=false"}, tokens...)
	}
	out, err := s.exec.Run(ctx, s.sshArgs(quoteRemote(tokens...))...)
	if err != nil {
		return "", fmt.Errorf("remote Compose %s failed or timed out; refresh server state before retrying", verb)
	}
	if len(out) > remoteSourceLimit {
		return "", fmt.Errorf("remote Compose output exceeded the safety byte limit")
	}
	if verb == "ps" {
		text, err := composePSOutput(out)
		if err != nil {
			return "", fmt.Errorf("remote Compose ps returned invalid service metadata")
		}
		if len(text) > OutputLimit {
			return "", fmt.Errorf("remote Compose output exceeded the safety byte limit")
		}
		return text, nil
	}
	return string(out), nil
}

// Revalidate the captured project against merged discovery and then check the
// private registry again: discovery's registry snapshot predates its daemon I/O.
func (d Docker) validateRemoteProject(ctx context.Context, p ComposeProject) (string, error) {
	if d.Exec == nil || p.Endpoint != d.Endpoint.Identity() || p.localBound || (p.Registered != (p.SourceScope == ComposeSourceServer)) {
		return "", fmt.Errorf("remote project authority unavailable")
	}
	rows, e := d.composeProjects(ctx)
	if e != nil {
		return "", fmt.Errorf("remote project discovery unavailable")
	}
	for _, r := range rows {
		if r.Project != nil && !r.Project.localBound && SameProject(r.Project, &p) {
			store, err := d.registry()
			if err != nil {
				return "", fmt.Errorf("remote project registry unavailable")
			}
			bindings, err := store.Read()
			if err != nil {
				return "", fmt.Errorf("remote project registry unavailable")
			}
			for _, binding := range bindings {
				if binding.Endpoint == p.Endpoint && binding.Name == p.Name {
					if p.Registered && SameProject(&binding, &p) {
						return r.State, nil
					}
					return "", fmt.Errorf("remote project association changed; refresh Source")
				}
			}
			if !p.Registered {
				return r.State, nil
			}
		}
	}
	return "", fmt.Errorf("remote project association changed; refresh Source")
}

func (d Docker) remoteRunner() (Executor, error) {
	runner := d.remoteExec
	if runner == nil {
		ssh, e := exec.LookPath("ssh")
		if e != nil {
			return nil, fmt.Errorf("OpenSSH client unavailable")
		}
		runner = Process{Path: ssh, Env: DockerEnvironment(os.Environ()), Limit: remoteWireLimit, Timeout: 11 * time.Minute}
	}
	return runner, nil
}

// remoteSource captures only remote projects without explicit local bindings.
func (d Docker) remoteSource(p ComposeProject) (*RemoteSource, error) {
	target, e := d.RemoteTarget()
	if e != nil {
		return nil, e
	}
	if p.Endpoint != d.Endpoint.Identity() || !RemoteUnbound(p) || (p.Registered != (p.SourceScope == ComposeSourceServer)) {
		return nil, fmt.Errorf("remote Compose source association unavailable")
	}
	if p.SourceScope == ComposeSourceServer {
		d = d.pinRemoteComposeDiscovery()
	}
	runner, e := d.remoteRunner()
	if e != nil {
		return nil, e
	}
	p.Files = append([]string{}, p.Files...)
	s := &RemoteSource{Name: p.Name, Target: target, Directory: p.Directory, Files: append([]string{}, p.Files...), exec: runner, discover: func(ctx context.Context) (string, error) { return d.validateRemoteProject(ctx, p) }}
	s.sealCapture()
	return s, nil
}

func (d Docker) RemoteComposeOpen(parent context.Context, p ComposeProject, index int) (*ComposeDocument, error) {
	s, e := d.remoteSource(p)
	if e != nil {
		return nil, e
	}
	if index < 0 || index >= len(s.Files) {
		return nil, fmt.Errorf("Compose file index unavailable")
	}
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	f, e := s.fetchFile(ctx, s.Files[index])
	if e != nil {
		return nil, e
	}
	p.Files = append([]string{}, p.Files...)
	return &ComposeDocument{Project: p, Index: index, Path: f.Path, Text: f.Content, remoteVersion: f.version, remoteCapture: &remoteDocumentCapture{project: cloneRemoteProject(p), index: index, path: f.Path, textDigest: sha256.Sum256([]byte(f.Content))}}, nil
}

func cloneRemoteProject(p ComposeProject) ComposeProject {
	p.Files = append([]string{}, p.Files...)
	return p
}

func (d Docker) RemoteComposeSave(parent context.Context, doc ComposeDocument, text string) (*ComposeDocument, error) {
	if len(text) > remoteSourceLimit || !utf8.ValidString(text) {
		return nil, fmt.Errorf("remote Compose source must be UTF-8 within the safety byte limit")
	}
	c := doc.remoteCapture
	if c == nil || doc.New || !SameProject(&doc.Project, &c.project) || doc.Index != c.index || doc.Path != c.path || sha256.Sum256([]byte(doc.Text)) != c.textDigest {
		return nil, fmt.Errorf("remote editor identity changed; reopen source")
	}
	s, e := d.remoteSource(doc.Project)
	if e != nil {
		return nil, e
	}
	if doc.Index < 0 || doc.Index >= len(s.Files) || doc.Path != s.Files[doc.Index] {
		return nil, fmt.Errorf("Compose file index unavailable")
	}
	version, e := s.saveVersion(parent, doc.Path, []byte(text), doc.remoteVersion)
	if e != nil {
		return nil, e
	}
	doc.Text = text
	doc.remoteVersion = version
	doc.remoteCapture = &remoteDocumentCapture{project: cloneRemoteProject(doc.Project), index: doc.Index, path: doc.Path, textDigest: sha256.Sum256([]byte(text))}
	return &doc, nil
}

func (d Docker) RemoteComposeVerb(ctx context.Context, p ComposeProject, verb string) (string, error) {
	s, e := d.remoteSource(p)
	if e != nil {
		return "", e
	}
	return s.ExecCompose(ctx, verb)
}
