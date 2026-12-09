package docker

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestMutationSafetyAndExactReference(t *testing.T) {
	ep := Endpoint{Host: "unix:///example.test"}
	r := &recordingRunner{output: []byte(`false`)}
	d := Docker{Exec: r, Endpoint: ep}
	container := Resource{Kind: Containers, Name: "demo-web", ID: "abc123", Target: "abc123", Key: "abc123", State: "exited"}
	action, err := NewAction("remove", container, ep.Identity())
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Mutate(context.Background(), action); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.calls[len(r.calls)-1], []string{"--host", "unix:///example.test", "container", "rm", "--", "abc123"}) {
		t.Fatal(r.calls)
	}
	running := container
	running.State = "running"
	if _, err = NewAction("remove", running, ep.Identity()); err == nil {
		t.Fatal("running removal accepted")
	}
	for _, name := range []string{"bridge", "host", "none"} {
		if _, err = NewAction("remove", Resource{Kind: Networks, Name: name, ID: "def456", Target: "def456"}, ep.Identity()); err == nil {
			t.Fatal("built-in network deletion")
		}
	}
	r.calls = nil
	r.output = []byte(`true`)
	if err = d.Mutate(context.Background(), action); err == nil || len(r.calls) != 1 {
		t.Fatal("fresh running check failed", r.calls, err)
	}
	action.Endpoint = "other"
	r.calls = nil
	if err = d.Mutate(context.Background(), action); err == nil || len(r.calls) != 0 {
		t.Fatal("context mismatch allowed")
	}
	image := Resource{Kind: Images, ID: "sha256:abc123", Name: "example.test/demo:latest", Target: "example.test/demo:latest"}
	action, err = NewAction("remove", image, ep.Identity())
	if err != nil {
		t.Fatal(err)
	}
	r.output = []byte(`"sha256:abc123"`)
	if err = d.Mutate(context.Background(), action); err != nil {
		t.Fatal(err)
	}
	args := r.calls[len(r.calls)-1]
	if args[len(args)-1] != image.Name {
		t.Fatal("tag removal silently targets ID", args)
	}
	r.output = []byte(`"sha256:changed"`)
	if err = d.Mutate(context.Background(), action); err == nil {
		t.Fatal("retag race not caught")
	}
	action, err = NewAction("restart", container, ep.Identity())
	if err != nil {
		t.Fatal(err)
	}
	r.output = nil
	if err = d.Mutate(context.Background(), action); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(r.calls[len(r.calls)-1], " "), "restart --timeout 10 -- abc123") {
		t.Fatal(r.calls)
	}
}
