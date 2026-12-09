package docker

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestImageOperationsExactArgvAndLongBudgets(t *testing.T) {
	ep := Endpoint{Host: "unix:///example.test"}
	runner := &recordingRunner{output: []byte(`"sha256:abc123"`)}
	d := Docker{Exec: runner, Endpoint: ep}
	r := Resource{Kind: Images, Key: "sha256:abc123|example.test/demo:latest", ID: "sha256:abc123", Target: "example.test/demo:latest", Name: "example.test/demo:latest"}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0600)
	for _, tc := range []struct {
		kind string
		v    map[string]string
		want []string
	}{{"image.pull", map[string]string{"reference": "example.test/demo:latest"}, []string{"image", "pull", "--", "example.test/demo:latest"}}, {"image.push", nil, []string{"image", "push", "--", "example.test/demo:latest"}}, {"image.tag", map[string]string{"reference": "example.test/demo:copy"}, []string{"image", "tag", "--", "example.test/demo:latest", "example.test/demo:copy"}}, {"image.build", map[string]string{"directory": dir, "tag": "example.test/demo:built"}, []string{"image", "build", "--progress", "plain", "--tag", "example.test/demo:built", "--file", filepath.Join(dir, "Dockerfile"), "--", dir}}, {"image.history", nil, []string{"image", "history", "--no-trunc", "--format", `{"ID":{{json .ID}},"CreatedAt":{{json .CreatedAt}},"Size":{{json .Size}}}`, "--", "example.test/demo:latest"}}} {
		t.Run(tc.kind, func(t *testing.T) {
			o, err := d.Prepare(context.Background(), Draft{Kind: tc.kind, Resource: r, Values: tc.v, Endpoint: ep.Identity()})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(o.Args, tc.want) {
				t.Fatalf("%q != %q", o.Args, tc.want)
			}
			if tc.kind == "image.pull" || tc.kind == "image.push" || tc.kind == "image.build" {
				if o.Budget < 5*time.Minute {
					t.Fatal("unrealistic long-operation budget")
				}
			}
			if tc.kind == "image.history" && !o.ReadOnly {
				t.Fatal("history should be read-only")
			}
		})
	}
	o, err := d.Prepare(context.Background(), Draft{Kind: "image.build", Values: map[string]string{"directory": dir, "tag": "example.test/demo:built"}, Endpoint: ep.Identity()})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\nLABEL demo=changed\n"), 0600)
	if _, err = d.Execute(context.Background(), o); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("changed build source accepted", err)
	}
}
