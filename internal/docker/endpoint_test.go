package docker

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

type recordingRunner struct {
	calls  [][]string
	output []byte
	err    error
}

func (r *recordingRunner) Run(_ context.Context, a ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, a...))
	if len(a) >= 2 && a[0] == "context" && a[1] == "show" {
		return []byte("default\n"), r.err
	}
	if len(a) >= 2 && a[0] == "context" && a[1] == "inspect" {
		return []byte(`[{"Name":"default","Endpoints":{"docker":{"Host":"unix:///example.test/docker.sock"}}}]`), r.err
	}
	return r.output, r.err
}

func TestEndpointPrecedenceAndPinning(t *testing.T) {
	for _, tc := range []struct {
		explicit string
		env      []string
		want     []string
		banner   string
	}{
		{"chosen", []string{"DOCKER_CONTEXT=other", "DOCKER_HOST=tcp://user:secret@example.test"}, []string{"--context", "chosen"}, "chosen"},
		{"", []string{"DOCKER_CONTEXT=chosen", "DOCKER_HOST=tcp://example.test"}, []string{"--context", "chosen"}, "chosen"},
		{"", []string{"DOCKER_HOST=tcp://user:secret@example.test"}, []string{"--host", "tcp://user:secret@example.test"}, "DOCKER_HOST override"},
		{"", nil, []string{"--context", "default"}, "default"},
	} {
		r := &recordingRunner{}
		ep, err := ResolveEndpoint(context.Background(), r, tc.explicit, tc.env)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(ep.Args(), tc.want) || ep.Banner() != tc.banner {
			t.Fatalf("endpoint %+v banner %q", ep, ep.Banner())
		}
		if strings.Contains(ep.Banner(), "secret") {
			t.Fatal("credentials leaked")
		}
		d := Docker{Exec: r, Endpoint: ep}
		_ = d.Check(context.Background())
		a := r.calls[len(r.calls)-1]
		want := append(append([]string{}, tc.want...), "version", "--format", "{{.Server.Version}}")
		if !reflect.DeepEqual(a, want) {
			t.Fatalf("not pinned: %q", a)
		}
	}
	got := DockerEnvironment([]string{"A=B", "DOCKER_CONTEXT=other", "DOCKER_HOST=bad", "DOCKER_TLS_VERIFY=1"})
	if !reflect.DeepEqual(got, []string{"A=B", "DOCKER_TLS_VERIFY=1"}) {
		t.Fatal(got)
	}
}
