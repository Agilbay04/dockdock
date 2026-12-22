package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type attachProbeRecorder struct {
	*filesystemRemote
	requests []string
}

type attachOnlyDiscovery struct{ *remoteDiscovery }

func (r attachOnlyDiscovery) Run(ctx context.Context, args ...string) ([]byte, error) {
	if slices.Equal(args, []string{"context", "inspect", "lab"}) || (len(args) >= 4 && args[0] == "--host" && args[1] == "ssh://ops@lab.example.test:2222" && (args[2] == "compose" || args[2] == "container") && args[3] == "ls") {
		return r.remoteDiscovery.Run(ctx, args...)
	}
	return nil, fmt.Errorf("unexpected command during metadata operation: %q", args)
}

func (r *attachProbeRecorder) RunInput(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	var req struct {
		Op    string
		Files []string
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, err
	}
	if req.Op == "probe" {
		r.requests = append(r.requests, string(input))
		if !slices.Equal(args[:len(args)-1], []string{"-o", "BatchMode=yes", "-T", "-p", "2222", "--", "ops@lab.example.test"}) {
			return nil, fmt.Errorf("unexpected SSH target")
		}
	}
	result, err := r.filesystemRemote.RunInput(ctx, input, args...)
	if req.Op == "probe" && strings.Contains(string(result), `"content"`) {
		return nil, fmt.Errorf("probe returned contents")
	}
	return result, err
}

func sshAttachDraft(d Docker, p ComposeProject, files string) Draft {
	return Draft{Kind: "compose.local.attach", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": p.Name, "directory": p.Directory, "files": files}}
}

func TestAutoSSHAttachPersistsWithoutContainersAndRoutes(t *testing.T) {
	ctx := context.Background()
	d, p, discovery, remote := remoteDockerFixture(t)
	discovery.absent = true
	d.Exec = attachOnlyDiscovery{discovery}
	recorder := &attachProbeRecorder{filesystemRemote: remote}
	d.remoteExec = recorder
	before := map[string]os.FileInfo{}
	for _, f := range p.Files {
		if err := os.WriteFile(f, []byte("# private-fixture\nservices: {}\n"), 0640); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		before[f] = info
	}
	draft := sshAttachDraft(d, p, `["override.yml","compose.yml"]`)
	o, err := d.Prepare(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	review := strings.Join(o.Preview, "\n")
	for _, value := range []string{"lab.example.test", "app", p.Directory, "metadata only"} {
		if !strings.Contains(review, value) {
			t.Errorf("review missing %q: %s", value, review)
		}
	}
	if len(recorder.requests) != 1 || strings.Index(review, "override.yml") >= strings.Index(review, "compose.yml") || len(o.Sources) != 0 || len(o.Args) != 0 {
		t.Fatalf("not an ordered server-only proof: %+v", o)
	}
	if rows, err := d.composeProjects(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("before approval: %+v %v", rows, err)
	}
	if _, err := d.Execute(ctx, o); err != nil {
		t.Fatal(err)
	}
	if remote.calls != 2 || len(recorder.requests) != 2 {
		t.Fatalf("Attach must dispatch only read-only proofs, got %d calls", remote.calls)
	}
	for _, f := range p.Files {
		info, err := os.Stat(f)
		b, readErr := os.ReadFile(f)
		if err != nil || readErr != nil || !os.SameFile(before[f], info) || !before[f].ModTime().Equal(info.ModTime()) || string(b) != "# private-fixture\nservices: {}\n" {
			t.Fatal("Attach changed a server fixture", err, readErr)
		}
	}
	b, err := os.ReadFile(d.Store.Path)
	if err != nil || strings.Contains(string(b), "private-fixture") {
		t.Fatalf("registry must persist only path metadata: %v", err)
	}
	restarted := d
	restarted.Store = &Registry{Path: d.Store.Path}
	rows, err := restarted.composeProjects(ctx)
	if err != nil || len(rows) != 1 || rows[0].State != "registered" || !rows[0].Project.Registered {
		t.Fatalf("after restart: %+v %v", rows, err)
	}
	attached := *rows[0].Project
	if !RemoteUnbound(attached) || !slices.Equal(attached.Files, []string{p.Files[1], p.Files[0]}) {
		t.Fatalf("wrong source authority: %+v", attached)
	}
	if _, err := restarted.OpenComposeFile(ctx, attached, 0); err == nil {
		t.Fatal("opened attached server path locally")
	}
	if doc, err := restarted.RemoteComposeOpen(ctx, attached, 0); err != nil || doc.Path != p.Files[1] {
		t.Fatalf("remote Source: %+v %v", doc, err)
	}
	if out, err := restarted.RemoteComposeVerb(ctx, attached, "ps"); err != nil || out != "No service containers" {
		t.Fatalf("remote Ps: %q %v", out, err)
	}
	if _, err := restarted.RemoteComposeVerb(ctx, attached, "down"); err == nil {
		t.Fatal("Down allowed without discovered services")
	}
	for _, f := range p.Files {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	calls := remote.calls
	remove, err := restarted.Prepare(ctx, Draft{Kind: "compose.unregister", Resource: rows[0], Endpoint: attached.Endpoint})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Execute(ctx, remove); err != nil {
		t.Fatal(err)
	}
	if remote.calls != calls {
		t.Fatal("Unregister contacted server filesystem or Compose")
	}
	if rows, err = restarted.composeProjects(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("after unregister: %+v %v", rows, err)
	}
}

func TestAutoSSHAttachNeverFallsBackToLocal(t *testing.T) {
	ctx := context.Background()
	d, p, discovery, _ := remoteDockerFixture(t)
	discovery.absent = true
	if _, err := d.Prepare(ctx, sshAttachDraft(d, p, `["missing.yml"]`)); err == nil || !strings.Contains(err.Error(), "server") {
		t.Fatalf("expected remote proof error, got %v", err)
	}
	remote := d.remoteExec.(*filesystemRemote)
	for _, bad := range []string{`["../compose.yml"]`, `["/elsewhere/compose.yml"]`, `["compose.yml","compose.yml"]`, `["compose.yml","./override.yml"]`} {
		calls := remote.calls
		if _, err := d.Prepare(ctx, sshAttachDraft(d, p, bad)); err == nil || remote.calls != calls {
			t.Fatalf("unsafe path reached server proof: %s: %v", bad, err)
		}
	}
	if err := os.Symlink(p.Files[0], filepath.Join(p.Directory, "alias.yml")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Prepare(ctx, sshAttachDraft(d, p, `["alias.yml"]`)); err == nil || !strings.Contains(err.Error(), "server") {
		t.Fatalf("server helper accepted symlink: %v", err)
	}
	d.Endpoint = Endpoint{Host: "ssh://ops@lab.example.test:2222"}
	if _, err := d.Prepare(ctx, sshAttachDraft(d, p, `["compose.yml"]`)); err == nil || !strings.Contains(err.Error(), "named SSH Docker context") {
		t.Fatalf("host override: %v", err)
	}
}

func TestAutoSSHAttachRejectsRegistryWriterDuringFinalDiscovery(t *testing.T) {
	ctx := context.Background()
	d, p, discovery, remote := remoteDockerFixture(t)
	discovery.absent = true
	o, err := d.Prepare(ctx, sshAttachDraft(d, p, `["compose.yml"]`))
	if err != nil {
		t.Fatal(err)
	}
	competing := &Registry{Path: d.Store.Path}
	p.Files = p.Files[1:]
	discovery.onList = func(ctx context.Context, kind string) {
		if kind == "container" {
			if err := competing.Register(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := d.Execute(ctx, o); err == nil || !strings.Contains(err.Error(), "registrations changed") {
		t.Fatalf("late registry insert was not rejected: %v", err)
	}
	entries, err := d.Store.Read()
	if err != nil || len(entries) != 1 || !slices.Equal(entries[0].Files, p.Files) || remote.calls != 2 {
		t.Fatalf("late registry insert not preserved: %+v %v remote calls %d", entries, err, remote.calls)
	}
}

func TestServerAttachmentCannotRunAgainstDifferentSameNameProject(t *testing.T) {
	ctx := context.Background()
	d, p, discovery, remote := remoteDockerFixture(t)
	discovery.absent = true
	o, err := d.Prepare(ctx, sshAttachDraft(d, p, `["compose.yml","override.yml"]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Execute(ctx, o); err != nil {
		t.Fatal(err)
	}
	rows, err := d.composeProjects(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("missing attachment: %+v %v", rows, err)
	}
	attached := *rows[0].Project
	// Simulate another actor starting a project with the same name but a
	// different file order while the app's review may still be open.
	discovery.absent = false
	discovery.project.Files = []string{p.Files[1], p.Files[0]}
	calls := remote.calls
	for _, verb := range []string{"up", "down", "ps"} {
		if _, err := d.RemoteComposeVerb(ctx, attached, verb); err == nil || !strings.Contains(err.Error(), "does not match") {
			t.Errorf("%s: %v", verb, err)
		}
	}
	if remote.calls != calls {
		t.Fatal("dispatched against a different same-name project")
	}
	if _, err := d.RemoteComposeOpen(ctx, attached, 0); err != nil {
		t.Fatal("explicitly attached source should remain available", err)
	}
	discovery.project.Files = p.Files
	if _, err := d.RemoteComposeVerb(ctx, attached, "ps"); err != nil {
		t.Fatal("matching live project should remain actionable", err)
	}
}

func TestAutoSSHAttachPinsDiscoveryForLaunchFromNamedContext(t *testing.T) {
	ctx := context.Background()
	d, p, discovery, _ := remoteDockerFixture(t)
	discovery.absent = true
	d.Endpoint.executionAddress = ""        // launched by context name, not Connections
	d.Exec = attachOnlyDiscovery{discovery} // rejects any --context discovery
	o, err := d.Prepare(ctx, sshAttachDraft(d, p, `["compose.yml"]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Execute(ctx, o); err != nil {
		t.Fatal(err)
	}
	if _, err := d.RemoteComposeVerb(ctx, *o.Project, "ps"); err != nil {
		t.Fatal(err)
	}
}

func TestAutoSSHAttachRejectsStaleProofDuplicateAndEndpoint(t *testing.T) {
	ctx := context.Background()
	d, p, discovery, remote := remoteDockerFixture(t)
	discovery.absent = true
	draft := sshAttachDraft(d, p, `["compose.yml","override.yml"]`)
	o, err := d.Prepare(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(p.Files[0], filepath.Join(p.Directory, "old.yml")); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p.Files[0], []byte("services: {}\n"), 0640); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Execute(ctx, o); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale file proof: %v", err)
	}
	o, err = d.Prepare(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	discovery.absent = false
	if _, err = d.Execute(ctx, o); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("late discovery: %v", err)
	}
	discovery.absent = true
	o.Project.Files[0], o.Project.Files[1] = o.Project.Files[1], o.Project.Files[0]
	if _, err = d.Execute(ctx, o); err == nil || !strings.Contains(err.Error(), "captured operation changed") {
		t.Fatalf("reordered approval: %v", err)
	}
	o, err = d.Prepare(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	calls := remote.calls
	discovery.connection.contexts["lab"] = "ssh://ops@changed.example.test:2222"
	if _, err = d.Execute(ctx, o); err == nil || remote.calls != calls {
		t.Fatalf("changed context consumed proof: %v", err)
	}
	if entries, err := d.Store.Read(); err != nil || len(entries) != 0 {
		t.Fatalf("stale approval persisted: %+v %v", entries, err)
	}
}
