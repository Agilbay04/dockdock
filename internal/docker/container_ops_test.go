package docker

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestContainerPauseRenameAndInteractiveArgv(t *testing.T) {
	ep := Endpoint{Host: "unix:///example.test"}
	r := fixtureRows()[0]
	d := Docker{Exec: &recordingRunner{}, Endpoint: ep}
	for _, tc := range []struct {
		kind string
		v    map[string]string
		want []string
	}{{"container.pause", nil, []string{"container", "pause", "--", "abc123"}}, {"container.unpause", nil, []string{"container", "unpause", "--", "abc123"}}, {"container.rename", map[string]string{"name": "sample-worker"}, []string{"container", "rename", "--", "abc123", "sample-worker"}}, {"container.exec", map[string]string{"argv": `["sh","-c","echo '$HOME; demo-web'"]`, "user": "1000", "workdir": "/app"}, []string{"container", "exec", "--interactive", "--tty", "--user", "1000", "--workdir", "/app", "--", "abc123", "sh", "-c", "echo '$HOME; demo-web'"}}} {
		t.Run(tc.kind, func(t *testing.T) {
			o, err := d.Prepare(context.Background(), Draft{Kind: tc.kind, Resource: r, Values: tc.v, Endpoint: ep.Identity()})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(o.Args, tc.want) {
				t.Fatalf("%q != %q", o.Args, tc.want)
			}
			if tc.kind == "container.exec" {
				if !o.Interactive || !strings.Contains(strings.Join(o.Preview, " "), "sh") {
					t.Fatal("no interactive shell disclosure")
				}
				d.Exec = Process{Path: os.Args[0], Env: []string{"A=B"}}
				cmd, err := d.Interactive(context.Background(), o)
				if err != nil || !reflect.DeepEqual(cmd.Args[1:], append(ep.Args(), tc.want...)) || !reflect.DeepEqual(cmd.Env, []string{"A=B"}) {
					t.Fatal(cmd, err)
				}
				if cmd.Stdin != nil || cmd.Stdout != nil {
					t.Fatal("ExecProcess must own terminal streams")
				}
				d.Exec = &recordingRunner{}
			}
		})
	}
	if _, err := d.Prepare(context.Background(), Draft{Kind: "container.exec", Resource: r, Values: map[string]string{"argv": `[]`}, Endpoint: ep.Identity()}); err == nil {
		t.Fatal("empty exec command accepted")
	}
}
