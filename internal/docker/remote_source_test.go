package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func remoteSourceFixture(t *testing.T) (*RemoteSource, *filesystemRemote, *Docker) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("local server-helper harness requires POSIX; not native Windows runtime coverage")
	}
	r := &connectionRunner{contexts: map[string]string{"lab": "ssh://ops@lab.example.test:2222"}}
	c, ep, e := inspectConnection(context.Background(), r, "lab")
	if e != nil {
		t.Fatal(e)
	}
	ep.executionAddress = c.Address
	remote := &filesystemRemote{}
	d := &Docker{Exec: r, Endpoint: ep, Store: &Registry{Path: filepath.Join(t.TempDir(), "projects.json")}, remoteExec: remote}
	s := &RemoteSource{Name: "app", Target: RemoteTarget{Name: "lab", Identity: c.Identity, User: "ops", Host: "lab.example.test", Port: "2222"}, exec: remote, discover: func(ctx context.Context) (string, error) { return "running(1), exited(1)", d.verify(ctx) }}
	return s, remote, d
}

type remoteDiscovery struct {
	connection *connectionRunner
	project    ComposeProject
	absent     bool
	state      string
	labelsOnly bool
	onList     func(context.Context, string)
}

func (r *remoteDiscovery) Run(ctx context.Context, a ...string) ([]byte, error) {
	if len(a) > 2 && (a[0] == "--context" || a[0] == "--host") {
		if len(a) > 3 && a[3] == "ls" && r.onList != nil {
			r.onList(ctx, a[2])
		}
		if a[2] == "compose" {
			if r.absent || r.labelsOnly {
				return []byte("[]"), nil
			}
			return json.Marshal([]map[string]string{{"Name": r.project.Name, "Status": r.state, "ConfigFiles": strings.Join(r.project.Files, ",")}})
		}
		if a[2] == "container" {
			if r.absent {
				return nil, nil
			}
			return json.Marshal(map[string]string{"Project": r.project.Name, "Directory": r.project.Directory, "Files": strings.Join(r.project.Files, ",")})
		}
		return nil, fmt.Errorf("unexpected discovery")
	}
	return r.connection.Run(ctx, a...)
}

func remoteDockerFixture(t *testing.T) (Docker, ComposeProject, *remoteDiscovery, *filesystemRemote) {
	t.Helper()
	s, remote, d := remoteSourceFixture(t)
	dir := t.TempDir()
	p := ComposeProject{Name: "app", Directory: dir, Files: []string{filepath.Join(dir, "compose.yml"), filepath.Join(dir, "override.yml")}, Endpoint: d.Endpoint.Identity(), remote: true}
	for _, f := range p.Files {
		if e := os.WriteFile(f, []byte("services: {}\n"), 0640); e != nil {
			t.Fatal(e)
		}
	}
	r := &remoteDiscovery{connection: d.Exec.(*connectionRunner), project: p, state: "running(1), exited(1)"}
	d.Exec = r
	_ = s
	return *d, p, r, remote
}

func TestRemotePathTokenRejectsInjection(t *testing.T) {
	for _, bad := range []string{
		"", "relative/path", "/has space/docker-compose.yml", "/x;rm -rf /",
		"/x|tee", "/x$(id)", "/x`id`", "/x&&id", "/x>out", "/x<in", "/x'q", "/x\"q",
		"/x\nid", "/x\rid", "/x\x00", "/-leading", "/../escape", "/a/../../b",
		"/a//b", "/a/./b", "/trailing/", "/uni\u00e7ode", "/back\\slash", "/x*", "/x?",
		"/x[", "/x]", "/x{", "/x}", "/x~", "/x!", "/x#", "/x%", "/x:", strings.Repeat("/a", 300),
	} {
		if got, err := validateRemotePath(bad); err == nil {
			t.Fatalf("injection accepted %q -> %q", bad, got)
		}
	}
	for _, good := range []string{
		"/srv/app/docker-compose.yml", "/srv/app/docker-compose.override.yaml",
		"/home/ops/proj_1/app.env.example", "/data/a.b-c_d/e",
	} {
		got, err := validateRemotePath(good)
		if err != nil || got != good {
			t.Fatalf("valid path refused %q: %q %v", good, got, err)
		}
	}
}

func TestRemoteTargetRequiresPinnedSSHConnection(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock", "lab": "ssh://ops@lab.example.test:2222"}}
	ep, err := ResolveEndpoint(ctx, r, "default", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := Docker{Exec: r, Endpoint: ep}
	if _, err = d.RemoteTarget(); err == nil {
		t.Fatal("Local endpoint offered remote Compose")
	}
	c, cep, err := inspectConnection(ctx, r, "lab")
	if err != nil {
		t.Fatal(err)
	}
	cep.executionAddress = c.Address
	d = Docker{Exec: r, Endpoint: cep}
	target, err := d.RemoteTarget()
	if err != nil {
		t.Fatal(err)
	}
	want := RemoteTarget{Name: "lab", Identity: c.Identity, User: "ops", Host: "lab.example.test", Port: "2222"}
	if target != want {
		t.Fatalf("target %+v want %+v", target, want)
	}
}
func TestRemoteAuthorityRevalidatedBeforeIO(t *testing.T) {
	for _, mode := range []string{"removed", "directory", "ordered-files", "endpoint", "late-attach", "registered-tamper"} {
		t.Run(mode, func(t *testing.T) {
			d, p, r, remote := remoteDockerFixture(t)
			ctx := context.Background()
			doc, e := d.RemoteComposeOpen(ctx, p, 0)
			if e != nil {
				t.Fatal(e)
			}
			before := remote.calls
			switch mode {
			case "removed":
				r.absent = true
			case "directory":
				r.project.Directory = filepath.Dir(p.Directory)
			case "ordered-files":
				r.project.Files = []string{p.Files[1], p.Files[0]}
			case "endpoint":
				r.connection.contexts["lab"] = "ssh://changed.example.test"
			case "late-attach":
				bound := p
				bound.Registered = true
				if e = d.Store.Register(ctx, bound); e != nil {
					t.Fatal(e)
				}
			case "registered-tamper":
				p.Registered = true
				doc.Project.Registered = true
			}
			if _, e = d.RemoteComposeOpen(ctx, p, 0); e == nil {
				t.Fatal("stale open accepted")
			}
			if _, e = d.RemoteComposeSave(ctx, *doc, "services: {web: {}}\n"); e == nil {
				t.Fatal("stale save accepted")
			}
			if _, e = d.RemoteComposeVerb(ctx, p, "up"); e == nil {
				t.Fatal("stale exec accepted")
			}
			if remote.calls != before {
				t.Fatal("stale authority reached file/exec channel", remote.calls, before)
			}
		})
	}
}

func TestRemoteDocumentRejectsExportedFieldTampering(t *testing.T) {
	for _, mode := range []string{"index", "path", "name", "directory", "files", "text"} {
		t.Run(mode, func(t *testing.T) {
			d, p, _, remote := remoteDockerFixture(t)
			ctx := context.Background()
			doc, e := d.RemoteComposeOpen(ctx, p, 0)
			if e != nil {
				t.Fatal(e)
			}
			before := remote.calls
			switch mode {
			case "index":
				doc.Index = 1
				doc.Path = p.Files[1]
			case "path":
				doc.Path = p.Files[1]
			case "name":
				doc.Project.Name = "other"
			case "directory":
				doc.Project.Directory = filepath.Dir(p.Directory)
			case "files":
				doc.Project.Files = []string{p.Files[1], p.Files[0]}
			case "text":
				doc.Text = "forged"
			}
			if _, e = d.RemoteComposeSave(ctx, *doc, "services: {web: {}}\n"); e == nil {
				t.Fatal("tampered document accepted")
			}
			if remote.calls != before {
				t.Fatal("tampered document reached file channel")
			}
		})
	}
}

func TestRemoteSaveRejectsOversizedTextBeforeCopy(t *testing.T) {
	d, p, _, remote := remoteDockerFixture(t)
	doc, err := d.RemoteComposeOpen(context.Background(), p, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("x", 4*remoteSourceLimit)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err = d.RemoteComposeSave(context.Background(), *doc, text)
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Fatal("oversized text accepted")
	}
	if after.TotalAlloc-before.TotalAlloc > uint64(remoteSourceLimit) {
		t.Fatal("oversized source copied before validating its length")
	}
	if remote.calls != 1 {
		t.Fatal("oversized source reached file channel")
	}
}

func TestRemoteComposeVerbRechecksRegistryAfterDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		wantCalls   int
	}{
		{"attach-during-compose-list", "compose", 0},
		{"attach-during-container-list", "container", 0},
		{"unreadable-registry", "container", 0},
		{"other-project", "container", 1},
		{"other-endpoint", "container", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, discovery, remote := remoteDockerFixture(t)
			ctx := context.Background()
			rows, err := d.List(ctx, Compose)
			if err != nil || len(rows) != 1 || !SameProject(rows[0].Project, &p) || rows[0].Project.Registered {
				t.Fatalf("initial unbound discovery: rows=%v err=%v", rows, err)
			}
			changed := false
			discovery.onList = func(ctx context.Context, query string) {
				if query != tc.query || changed {
					return
				}
				if tc.name == "unreadable-registry" {
					if err := os.WriteFile(d.Store.Path, []byte("invalid registry"), 0600); err != nil {
						t.Fatal(err)
					}
				} else {
					binding := p
					// Local Attach need not use the daemon's paths or file order.
					binding.Files = []string{p.Files[1]}
					switch tc.name {
					case "other-project":
						binding.Name = "other"
					case "other-endpoint":
						binding.Endpoint = "other"
					}
					otherSession := &Registry{Path: d.Store.Path}
					if err := otherSession.Register(ctx, binding); err != nil {
						t.Fatalf("register local binding during %s ls: %v", query, err)
					}
				}
				changed = true
			}
			_, err = d.RemoteComposeVerb(ctx, *rows[0].Project, "stop")
			if !changed {
				t.Fatalf("registry did not change during %s ls", tc.query)
			}
			if remote.calls != tc.wantCalls || (err != nil) != (tc.wantCalls == 0) {
				t.Fatalf("on-server stop: SSH calls=%d want=%d err=%v", remote.calls, tc.wantCalls, err)
			}
		})
	}
}

func TestRemoteComposeVerbRechecksDiscoveredLifecycle(t *testing.T) {
	for _, tc := range []struct{ name, verb, changed, reason string }{
		{"start-running", "start", "running(1)", "No known stopped services"},
		{"start-labels-only", "start", "labels-only", "No known stopped services"},
		{"stop-exited", "stop", "exited(1)", "No known running services"},
		{"restart-paused", "restart", "paused(1)", "No known running services"},
		{"down-unknown", "down", "unknown", "Existing project resources unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, discovery, remote := remoteDockerFixture(t)
			ctx := context.Background()
			rows, err := d.List(ctx, Compose)
			if err != nil || len(rows) != 1 || rows[0].State != "running(1), exited(1)" {
				t.Fatalf("eligible initial discovery: %v %v", rows, err)
			}
			discovery.state = tc.changed
			discovery.labelsOnly = tc.changed == "labels-only"
			if _, err := d.RemoteComposeVerb(ctx, *rows[0].Project, tc.verb); err == nil || !strings.Contains(err.Error(), tc.reason) || remote.calls != 0 {
				t.Fatalf("ineligible fresh state dispatched or not explained: calls=%d err=%v", remote.calls, err)
			}
			discovery.state, discovery.labelsOnly = "running(1), exited(1)", false
			if _, err := d.RemoteComposeVerb(ctx, p, tc.verb); err != nil || remote.calls != 1 {
				t.Fatalf("eligible fresh state did not dispatch exactly once: calls=%d err=%v", remote.calls, err)
			}
		})
	}
}

func TestRemoteComposeVerbQuotedExactness(t *testing.T) {
	for verb, extra := range remoteComposeVerbs {
		d, p, _, remote := remoteDockerFixture(t)
		if _, e := d.RemoteComposeVerb(context.Background(), p, verb); e != nil {
			t.Fatal(e)
		}
		want := []string{"docker", "compose", "--project-directory", p.Directory, "-p", p.Name}
		if verb == "up" || verb == "down" {
			want = append([]string{"env", "COMPOSE_REMOVE_ORPHANS=false"}, want...)
		}
		for _, f := range p.Files {
			want = append(want, "-f", f)
		}
		want = append(want, extra...)
		if len(remote.argv) != 1 || !reflect.DeepEqual(remote.argv[0], []string{"-o", "BatchMode=yes", "-T", "-p", "2222", "--", "ops@lab.example.test", quoteRemote(want...)}) {
			t.Fatalf("wrong pinned command: %q", remote.argv)
		}
	}
	if got := remoteComposeVerbs["up"]; !reflect.DeepEqual(got, []string{"up", "--detach", "--no-build", "--pull", "missing", "--remove-orphans=false"}) {
		t.Fatalf("Compose Up must pull only missing images, got %q", got)
	}
	d, p, _, remote := remoteDockerFixture(t)
	for _, verb := range []string{"exec", "run", "rm", "build", "pull", "up;id", ""} {
		if _, e := d.RemoteComposeVerb(context.Background(), p, verb); e == nil {
			t.Fatal("arbitrary verb accepted")
		}
	}
	if remote.calls != 0 {
		t.Fatal("invalid verb reached SSH")
	}
}
