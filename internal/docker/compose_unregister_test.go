package docker

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func unregisterDraft(d Docker, p ComposeProject) Draft {
	return Draft{Kind: "compose.unregister", Endpoint: d.Endpoint.Identity(), Resource: Resource{Kind: Compose, Key: p.Name, ID: p.Name, Target: p.Name, Name: p.Name, Project: &p}}
}

func TestUnregisterRunningProjectRemainsDiscoveredWithoutRegistration(t *testing.T) {
	d, p := editorFixture(t)
	runner := &composeRunner{compose: `[{"Name":"demo","Status":"running(1)","ConfigFiles":"/example.test/missing/compose.yaml"}]`}
	d.Exec = runner
	ctx := context.Background()
	before, _ := os.ReadFile(p.Files[0])
	o, err := d.Prepare(ctx, unregisterDraft(d, p))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Execute(ctx, o); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 0 {
		t.Fatal("Unregister invoked Docker", runner.calls)
	}
	after, _ := os.ReadFile(p.Files[0])
	if string(after) != string(before) {
		t.Fatal("source bytes changed")
	}
	rows, err := d.List(ctx, Compose)
	if err != nil || len(rows) != 1 || rows[0].Project.Registered || rows[0].State != "running(1)" {
		t.Fatal("running discovery lost", rows, err)
	}
	if !strings.Contains(rows[0].Summary, "discovered") {
		t.Fatal("registration status hidden", rows[0].Summary)
	}
}

func TestUnregisterRejectsStaleOrForgedApprovalWithoutWrites(t *testing.T) {
	for _, mode := range []string{"directory", "ordered-files", "endpoint", "project-name", "preview", "args", "registry-target", "registry-other", "cancelled", "context-definition"} {
		t.Run(mode, func(t *testing.T) {
			d, p := editorFixture(t)
			ctx := context.Background()
			p.Files = append(p.Files, filepath.Join(p.Directory, "override.yaml"))
			if err := d.Store.Register(ctx, p); err != nil {
				t.Fatal(err)
			}
			o, err := d.Prepare(ctx, unregisterDraft(d, p))
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "directory":
				o.Project.Directory = filepath.Join(p.Directory, "other")
			case "ordered-files":
				o.Project.Files[0], o.Project.Files[1] = o.Project.Files[1], o.Project.Files[0]
			case "endpoint":
				d.Endpoint.Host = "unix:///changed.test"
			case "project-name":
				o.Draft.Resource.Name = "other"
			case "preview":
				o.Preview = []string{"different scope"}
			case "args":
				o.Args = []string{"compose", "down"}
			case "registry-target":
				p.Files[0], p.Files[1] = p.Files[1], p.Files[0]
				if err = d.Store.Register(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "registry-other":
				p.Name = "other"
				if err = d.Store.Register(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "context-definition":
				d.Endpoint.Context = "changed"
			}
			before, _ := os.ReadFile(d.Store.Path)
			// Endpoint identity must be rejected before invoking an unavailable executor.
			if _, err = d.Execute(ctx, o); err == nil {
				t.Fatal("stale/forged approval accepted")
			}
			after, _ := os.ReadFile(d.Store.Path)
			if string(after) != string(before) {
				t.Fatal("rejection wrote registry")
			}
		})
	}
}

func TestUnregisterRejectsDiscoveredUnknownAndMismatchedTargets(t *testing.T) {
	for _, mode := range []string{"discovered", "unknown", "ordered-files", "directory", "key", "id", "name", "target", "endpoint"} {
		t.Run(mode, func(t *testing.T) {
			d, p := editorFixture(t)
			switch mode {
			case "discovered":
				p.Registered = false
			case "unknown":
				p.Name = "unknown"
			case "ordered-files":
				p.Files = append(p.Files, filepath.Join(p.Directory, "override.yaml"))
			case "directory":
				p.Directory = filepath.Join(p.Directory, "other")
			case "endpoint":
				p.Endpoint = "other"
			}
			draft := unregisterDraft(d, p)
			switch mode {
			case "key":
				draft.Resource.Key = "other"
			case "id":
				draft.Resource.ID = "other"
			case "name":
				draft.Resource.Name = "other"
			case "target":
				draft.Resource.Target = "other"
			}
			before, _ := os.ReadFile(d.Store.Path)
			_, err := d.Prepare(context.Background(), draft)
			if err == nil {
				t.Fatal("unregistered/mismatched target accepted")
			}
			if mode == "discovered" && !strings.Contains(err.Error(), "no private registration") {
				t.Fatal("unfriendly discovered rejection", err)
			}
			after, _ := os.ReadFile(d.Store.Path)
			if string(before) != string(after) {
				t.Fatal("Prepare changed registry")
			}
		})
	}
}

type unregisterContextRunner struct{ recordingRunner }

func (r *unregisterContextRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, args...))
	return r.output, nil
}

func TestUnregisterRevalidatesPinnedContextWithoutDockerMutation(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged", true: "changed"}[changed], func(t *testing.T) {
			d, p := editorFixture(t)
			ctx := context.Background()
			runner := &unregisterContextRunner{recordingRunner{output: []byte("fixture-context")}}
			d.Exec = runner
			d.Endpoint.Context = "fixture"
			d.Endpoint.fingerprint = sha256.Sum256(runner.output)
			p.Endpoint = d.Endpoint.Identity()
			if err := d.Store.Register(ctx, p); err != nil {
				t.Fatal(err)
			}
			o, err := d.Prepare(ctx, unregisterDraft(d, p))
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				runner.output = []byte("changed-context")
			}
			before, _ := os.ReadFile(d.Store.Path)
			_, err = d.Execute(ctx, o)
			if changed && err == nil {
				t.Fatal("changed context accepted")
			}
			if !changed && err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(d.Store.Path)
			if changed && string(before) != string(after) {
				t.Fatal("changed context wrote registry")
			}
			for _, args := range runner.calls {
				if strings.Join(args, " ") != "context inspect fixture" {
					t.Fatal("non-read-only context command", args)
				}
			}
		})
	}
}

func TestUnregisterDoesNotReadOrTouchBrokenSources(t *testing.T) {
	d, p := editorFixture(t)
	ctx := context.Background()
	o, err := d.Prepare(ctx, unregisterDraft(d, p))
	if err != nil {
		t.Fatal(err)
	}
	// Source contents and presence are deliberately NOT approval predicates for cleanup.
	raw := []byte("not: [valid yaml\n")
	if err = os.WriteFile(p.Files[0], raw, 0640); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(p.Files[0])
	if _, err = d.Execute(ctx, o); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p.Files[0])
	actual, _ := os.Stat(p.Files[0])
	if string(after) != string(raw) || !os.SameFile(info, actual) || actual.Mode().Perm() != 0640 {
		t.Fatal("source touched")
	}
	rows, err := d.Store.Read()
	if err != nil || len(rows) != 0 {
		t.Fatal("empty registry not retained", rows, err)
	}
	if _, err = os.Stat(d.Store.Path); err != nil {
		t.Fatal("empty registry deleted")
	}
}

func TestRegistryRemoveExactRejectsMismatchAndCancellation(t *testing.T) {
	for _, mode := range []string{"directory", "files", "name", "endpoint", "unregistered", "state", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			d, p := editorFixture(t)
			ctx := context.Background()
			state, err := registryState(d.Store)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "directory":
				p.Directory += "-other"
			case "files":
				p.Files = append(p.Files, filepath.Join(p.Directory, "override.yaml"))
			case "name":
				p.Name = "other"
			case "endpoint":
				p.Endpoint = "other"
			case "unregistered":
				p.Registered = false
			case "state":
				state = "stale"
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			before, _ := os.ReadFile(d.Store.Path)
			if err = d.Store.RemoveExact(ctx, p, state); err == nil {
				t.Fatal("invalid exact removal accepted")
			}
			after, _ := os.ReadFile(d.Store.Path)
			if string(after) != string(before) {
				t.Fatal("rejected removal wrote registry")
			}
		})
	}
}

type cancelBeforeRegistryPublish struct {
	context.Context
	checks int
}

func (c *cancelBeforeRegistryPublish) Err() error {
	c.checks++
	if c.checks >= 2 {
		return context.Canceled
	}
	return nil
}

func TestRegistryRemoveExactCancelledPublicationPreservesRegistration(t *testing.T) {
	d, p := editorFixture(t)
	state, err := registryState(d.Store)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(d.Store.Path)
	ctx := &cancelBeforeRegistryPublish{Context: context.Background()}
	if err = d.Store.RemoveExact(ctx, p, state); err != context.Canceled {
		t.Fatal("cancelled publication accepted", err)
	}
	after, _ := os.ReadFile(d.Store.Path)
	if string(before) != string(after) {
		t.Fatal("cancelled publication replaced registry")
	}
	entries, err := os.ReadDir(filepath.Dir(d.Store.Path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".projects-") {
			t.Fatal("temporary metadata leaked")
		}
	}
}

func TestUnregisterMissingDirectoryRemovesOnlyExactPrivateBinding(t *testing.T) {
	d, p := editorFixture(t)
	ctx := context.Background()
	// Private metadata remains removable even when the entire source directory is gone.
	p.Directory = filepath.Join(t.TempDir(), "missing")
	p.Files = []string{filepath.Join(p.Directory, "compose.yaml")}
	if err := d.Store.Register(ctx, p); err != nil {
		t.Fatal(err)
	}
	other := p
	other.Endpoint = "other-endpoint"
	if err := d.Store.Register(ctx, other); err != nil {
		t.Fatal(err)
	}
	o, err := d.Prepare(ctx, unregisterDraft(d, p))
	if err != nil {
		t.Fatal("Unregister must not need source files:", err)
	}
	if len(o.Args) != 0 || len(o.Sources) != 0 || o.ReadOnly {
		t.Fatal("metadata mutation must have no Docker argv/source guards")
	}
	if !strings.Contains(strings.Join(o.Preview, "\n"), "metadata only") {
		t.Fatal("missing removal scope")
	}
	before, _ := os.ReadFile(d.Store.Path)
	if len(before) == 0 {
		t.Fatal("fixture empty")
	}
	out, err := d.Execute(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "discovered") {
		t.Fatal("must explain remaining daemon-discovered rows", out)
	}
	rows, err := d.Store.Read()
	if err != nil || len(rows) != 1 || !SameProject(&rows[0], &other) {
		t.Fatal("wrong registration removed", rows, err)
	}
	info, err := os.Stat(d.Store.Path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("registry permissions changed", err)
	}
	if _, err = d.Execute(ctx, o); err == nil {
		t.Fatal("double execution accepted")
	}
}
