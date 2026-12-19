package docker

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestBuilderCachePruneUsesConfirmedUnusedOnlyOperation(t *testing.T) {
	ep := Endpoint{Host: "unix:///example.test"}
	r := &budgetRecordingRunner{
		output:        []byte("pruned cache"),
		inspectOutput: []byte("Name: chosen-builder\nDriver: docker\n"),
	}
	d := Docker{Exec: r, Endpoint: ep}
	o, err := d.Prepare(context.Background(), Draft{Kind: "builder.cache.prune", Endpoint: ep.Identity()})
	if err != nil {
		t.Fatal(err)
	}
	if !o.Destructive || !reflect.DeepEqual(o.Args, []string{"buildx", "prune", "--builder=chosen-builder", "--force"}) {
		t.Fatalf("prune must bind confirmation to the selected builder and retain unused-only default: %+v", o)
	}
	preview := strings.Join(o.Preview, " ")
	if strings.Contains(strings.Join(o.Args, " "), "--all") || !strings.Contains(preview, "dangling-cache") || !strings.Contains(preview, "chosen-builder") || !strings.Contains(preview, "In-use") {
		t.Fatalf("unsafe or ambiguous prune scope: %+v", o)
	}
	got, err := d.Execute(context.Background(), o)
	if err != nil || got != "pruned cache" {
		t.Fatal(got, err)
	}
	wantInspect := append(ep.Args(), "buildx", "inspect")
	wantPrune := append(ep.Args(), "buildx", "prune", "--builder=chosen-builder", "--force")
	if len(r.calls) != 3 || !reflect.DeepEqual(r.calls[0], wantInspect) || !reflect.DeepEqual(r.calls[1], wantInspect) || !reflect.DeepEqual(r.calls[2], wantPrune) {
		t.Fatalf("unexpected builder operations: %q", r.calls)
	}
}

func TestProductionBuilderCachePruneRunsValidatedBuildxCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a temporary POSIX CLI shim; Windows remains compile-covered")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	shim := filepath.Join(dir, "docker-shim")
	script := "#!/bin/sh\nprintf 'CALL\\n' >> \"$DOCKDOCK_TEST_ARGS\"\nprintf '%s\\n' \"$@\" >> \"$DOCKDOCK_TEST_ARGS\"\ncase \" $* \" in *\" buildx inspect \"*) printf 'Name: chosen-builder\\nDriver: docker\\n' ;; *) printf 'pruned cache' ;; esac\n"
	if err := os.WriteFile(shim, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ep := Endpoint{Host: "unix:///example.test"}
	d := Docker{
		Exec:     Process{Path: shim, Env: []string{"DOCKDOCK_TEST_ARGS=" + argsFile}, Limit: OutputLimit},
		Endpoint: ep,
	}
	o, err := d.Prepare(context.Background(), Draft{Kind: "builder.cache.prune", Endpoint: ep.Identity()})
	if err != nil {
		t.Fatal(err)
	}
	output, err := d.Execute(context.Background(), o)
	if err != nil || output != "pruned cache" {
		t.Fatalf("production Buildx execution: output=%q err=%v", output, err)
	}
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Split(strings.TrimSpace(string(data)), "CALL\n")
	if len(calls) != 4 || calls[0] != "" {
		t.Fatalf("unexpected production Buildx calls: %q", data)
	}
	gotInspect := strings.Split(strings.TrimSpace(calls[1]), "\n")
	gotRevalidate := strings.Split(strings.TrimSpace(calls[2]), "\n")
	gotPrune := strings.Split(strings.TrimSpace(calls[3]), "\n")
	wantInspect := append(ep.Args(), "buildx", "inspect")
	wantPrune := append(ep.Args(), "buildx", "prune", "--builder=chosen-builder", "--force")
	if !reflect.DeepEqual(gotInspect, wantInspect) || !reflect.DeepEqual(gotRevalidate, wantInspect) || !reflect.DeepEqual(gotPrune, wantPrune) {
		t.Fatalf("production executor argv inspect=%q revalidate=%q prune=%q", gotInspect, gotRevalidate, gotPrune)
	}
	if strings.Contains(strings.Join(gotPrune, " "), "--all") {
		t.Fatalf("production executor widened prune scope: %q", gotPrune)
	}
	if err := os.Remove(argsFile); err != nil {
		t.Fatal(err)
	}
	o.Args = []string{"buildx", "prune", "--all"}
	if _, err = d.Execute(context.Background(), o); err == nil || !strings.Contains(err.Error(), "captured operation changed") {
		t.Fatalf("tampered operation was not rejected before CLI dispatch: %v", err)
	}
	if _, err = os.Stat(argsFile); !os.IsNotExist(err) {
		t.Fatalf("tampered operation reached CLI: stat error %v", err)
	}
}

func TestBuilderCachePruneRejectsDefaultChangeAfterConfirmation(t *testing.T) {
	ep := Endpoint{Host: "unix:///example.test"}
	r := &pruneBuilderSwitchRunner{selected: "chosen-builder"}
	d := Docker{Exec: r, Endpoint: ep}
	o, err := d.Prepare(context.Background(), Draft{Kind: "builder.cache.prune", Endpoint: ep.Identity()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Execute(context.Background(), o); err == nil || !strings.Contains(err.Error(), "builder changed") {
		t.Fatalf("changed selected builder was not rejected before execution: %v", err)
	}
	if r.inspectCalls != 2 || r.pruneCalls != 0 {
		t.Fatalf("builder drift reached prune: inspect=%d prune=%d calls=%q", r.inspectCalls, r.pruneCalls, r.calls)
	}
}

type pruneBuilderSwitchRunner struct {
	selected     string
	inspectCalls int
	pruneCalls   int
	calls        [][]string
}

func (r *pruneBuilderSwitchRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, args...))
	buildx := -1
	for i, arg := range args {
		if arg == "buildx" {
			buildx = i
			break
		}
	}
	if buildx < 0 || buildx+1 >= len(args) {
		return nil, nil
	}
	switch args[buildx+1] {
	case "inspect":
		r.inspectCalls++
		name := r.selected
		if r.inspectCalls > 1 {
			name = "other-builder"
		}
		return []byte("Name: " + name + "\nDriver: docker\n"), nil
	case "prune":
		r.pruneCalls++
		return []byte("pruned cache"), nil
	default:
		return nil, nil
	}
}

func TestCreateRunContainerExactArgvAndFrozenInputs(t *testing.T) {
	ep := Endpoint{Host: "unix:///example.test"}
	r := &recordingRunner{output: []byte(`"sha256:abc123"`)}
	d := Docker{Exec: r, Endpoint: ep}
	for _, kind := range []string{"container.create", "container.run"} {
		t.Run(kind, func(t *testing.T) {
			values := map[string]string{"image": "example.test/demo:latest", "name": "demo-web", "argv": `["sh","-c","printf '%s' '$HOME; example.test'"]`, "ports": `["127.0.0.1:8080:80"]`, "env": `["TOKEN=hidden"]`, "mounts": `["type=volume,src=demo-web,dst=/data"]`}
			o, err := d.Prepare(context.Background(), Draft{Kind: kind, Values: values, Endpoint: ep.Identity()})
			if err != nil {
				t.Fatal(err)
			}
			values["name"] = "changed"
			if o.Draft.Values["name"] != "demo-web" {
				t.Fatal("draft not captured")
			}
			if strings.Contains(strings.Join(o.Preview, " "), "hidden") {
				t.Fatal("env leaked in preview")
			}
			verb := "create"
			want := []string{"container", verb, "--pull", "never"}
			if kind == "container.run" {
				want = []string{"container", "run", "--detach", "--pull", "never"}
			}
			want = append(want, "--name", "demo-web", "--publish", "127.0.0.1:8080:80", "--env", "TOKEN=hidden", "--mount", "type=volume,src=demo-web,dst=/data", "--", "example.test/demo:latest", "sh", "-c", "printf '%s' '$HOME; example.test'")
			if !reflect.DeepEqual(o.Args, want) {
				t.Fatalf("%q != %q", o.Args, want)
			}
			if len(r.calls) == 0 {
				t.Fatal("no local image binding")
			}
			if _, err = d.Execute(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			last := r.calls[len(r.calls)-1]
			if !reflect.DeepEqual(last, append(ep.Args(), want...)) {
				t.Fatal(last)
			}
		})
	}
	for _, bad := range []map[string]string{{"image": "--privileged"}, {"image": "example.test/demo", "argv": "sh -c bad"}, {"image": "example.test/demo", "env": `["NOVALUE"]`}, {"image": "example.test/demo", "ports": `["--network=host"]`}} {
		if _, err := d.Prepare(context.Background(), Draft{Kind: "container.run", Values: bad, Endpoint: ep.Identity()}); err == nil {
			t.Fatal("invalid form accepted", bad)
		}
	}
}
