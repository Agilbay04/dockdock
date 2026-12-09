package docker

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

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
