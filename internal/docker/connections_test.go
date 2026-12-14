package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

type connectionRunner struct {
	contexts   map[string]string
	current    string
	calls      [][]string
	versionErr error
}

func (r *connectionRunner) Run(_ context.Context, a ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, a...))
	if len(a) > 2 && (a[0] == "--context" || a[0] == "--host") {
		if a[2] == "version" {
			return []byte("27.0"), r.versionErr
		}
		return nil, fmt.Errorf("unexpected pinned command")
	}
	switch strings.Join(a[:min(2, len(a))], " ") {
	case "context ls":
		var out strings.Builder
		for n, h := range r.contexts {
			b, _ := json.Marshal(map[string]any{"Name": n, "Current": n == r.current, "DockerEndpoint": h})
			out.Write(b)
			out.WriteByte('\n')
		}
		return []byte(out.String()), nil
	case "context inspect":
		h, ok := r.contexts[a[2]]
		if !ok {
			return nil, fmt.Errorf("absent")
		}
		b, _ := json.Marshal([]any{map[string]any{"Name": a[2], "Endpoints": map[string]any{"docker": map[string]any{"Host": h}}}})
		return b, nil
	case "context create":
		r.contexts[a[2]] = strings.TrimPrefix(a[4], "host=")
		return nil, nil
	case "context update":
		if _, ok := r.contexts[a[2]]; !ok {
			return nil, fmt.Errorf("absent")
		}
		r.contexts[a[2]] = strings.TrimPrefix(a[4], "host=")
		return nil, nil
	case "context rm":
		delete(r.contexts, a[2])
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected command %q", a)
}
func TestConnectionMutationReadbackAndUncertainOutcomes(t *testing.T) {
	ctx := context.Background()
	for _, verb := range []string{"create", "rm"} {
		for _, outcome := range []string{"noop", "failed-after-write", "wrong-target"} {
			t.Run(verb+"/"+outcome, func(t *testing.T) {
				r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock", "unused": "ssh://unused.example.test"}, current: "default"}
				ep, err := ResolveEndpoint(ctx, r, "default", nil)
				if err != nil {
					t.Fatal(err)
				}
				writes := 0
				run := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
					if len(a) > 1 && a[0] == "context" && (a[1] == "create" || a[1] == "rm") {
						writes++
						if outcome == "noop" {
							return nil, nil
						}
						b, e := r.Run(ctx, a...)
						if outcome == "wrong-target" && verb == "create" {
							r.contexts[a[2]] = "ssh://changed.example.test"
						}
						if outcome == "wrong-target" && verb == "rm" {
							r.contexts[a[2]] = "ssh://replacement.example.test"
						}
						if outcome == "failed-after-write" {
							return nil, fmt.Errorf("untrusted ssh://ops:secret@example.test")
						}
						return b, e
					}
					return r.Run(ctx, a...)
				})
				d := Docker{Exec: run, Endpoint: ep}
				if verb == "create" {
					_, err = d.CreateConnection(ctx, SSHConnection{Name: "new", Host: "new.example.test"})
				} else {
					c, _, e := inspectConnection(ctx, r, "unused")
					if e != nil {
						t.Fatal(e)
					}
					err = d.RemoveConnection(ctx, c)
				}
				if err == nil || strings.Contains(err.Error(), "secret") || writes != 1 {
					t.Fatal("unverified result or rollback", err, writes)
				}
			})
		}
	}
}

func TestConnectFailureReturnsOriginalDockerAndIdentity(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock", "lab": "ssh://lab.example.test"}, versionErr: fmt.Errorf("offline")}
	ep, err := ResolveEndpoint(ctx, r, "default", nil)
	if err != nil {
		t.Fatal(err)
	}
	old := ep.Identity()
	d := Docker{Exec: r, Endpoint: ep}
	c, _, err := inspectConnection(ctx, r, "lab")
	if err != nil {
		t.Fatal(err)
	}
	next, err := d.Connect(ctx, c)
	if err == nil || next.Endpoint.Identity() != old || d.Endpoint.Identity() != old {
		t.Fatal("failed test switched app endpoint", err)
	}
	// Added private transport metadata must not change legacy named identities.
	legacy := Endpoint{Context: ep.Context, fingerprint: ep.fingerprint}
	if ep.Host != "" || ep.Identity() != legacy.Identity() {
		t.Fatal("named identity namespace changed")
	}
	for _, a := range r.calls {
		if len(a) > 1 && a[0] == "context" && a[1] != "inspect" {
			t.Fatal("read-only connect changed context", a)
		}
	}
}

func TestConnectionsRejectMalformedAndExcessMetadata(t *testing.T) {
	for _, data := range []string{
		`{"Name":"lab","Current":null,"DockerEndpoint":"ssh://example.test"}`,
		`{"Name":"lab","DockerEndpoint":"ssh://example.test"}`,
		`{"Name":"ssh://ops:secret@example.test","Current":false,"DockerEndpoint":"ssh://example.test"}`,
		`{"Name":"lab","Current":"yes","DockerEndpoint":"ssh://example.test"}`,
		strings.Repeat(`{"Name":"lab","Current":false,"DockerEndpoint":"ssh://example.test"}`+"\n", 2),
	} {
		r := &connectionRunner{contexts: map[string]string{"lab": "ssh://example.test"}}
		run := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
			if a[1] == "ls" {
				return []byte(data), nil
			}
			return r.Run(ctx, a...)
		})
		if _, err := (Docker{Exec: run}).Connections(context.Background()); err == nil {
			t.Fatalf("unsafe list accepted: %s", data)
		}
	}
	r := &connectionRunner{contexts: map[string]string{}}
	for i := 0; i <= connectionLimit; i++ {
		r.contexts[fmt.Sprintf("context-%d", i)] = "ssh://example.test"
	}
	if _, err := (Docker{Exec: r}).Connections(context.Background()); err == nil {
		t.Fatal("record cap missing")
	}
}

func TestConnectionsWholeSnapshotBounds(t *testing.T) {
	r := &connectionRunner{contexts: map[string]string{"one": "ssh://one.example.test", "two": "ssh://two.example.test"}}
	padded := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
		b, err := r.Run(ctx, a...)
		if len(a) > 1 && a[1] == "inspect" {
			b = append(b, []byte(strings.Repeat(" ", OutputLimit/2))...)
		}
		return b, err
	})
	if _, err := (Docker{Exec: padded}).Connections(context.Background()); !errors.Is(err, ErrOutputLimit) {
		t.Fatal("aggregate output not capped", err)
	}
	var deadline time.Time
	bounded := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
		limit, ok := ctx.Deadline()
		if !ok {
			t.Fatal("no whole-snapshot deadline")
		}
		if deadline.IsZero() {
			deadline = limit
		} else if !deadline.Equal(limit) {
			t.Fatal("deadline reset")
		}
		return r.Run(ctx, a...)
	})
	if _, err := (Docker{Exec: bounded}).Connections(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSSHConnectionReviewAddress(t *testing.T) {
	got, err := ValidateSSHConnection(SSHConnection{Name: "lab", Host: "[2001:db8::1]", User: "ops", Port: "2222"})
	if err != nil || got != "ssh://ops@[2001:db8::1]:2222" {
		t.Fatal(got, err)
	}
	got, err = ValidateSSHConnection(SSHConnection{Name: "lab", Host: "ssh://ops:secret@example.test"})
	if err == nil || got != "" || strings.Contains(err.Error(), "secret") {
		t.Fatal("unsafe review", got, err)
	}
}

func TestConnectionMetadataRejectsUnsafeSSH(t *testing.T) {
	for _, host := range []string{"ssh://-oProxyCommand=bad", "ssh://%0A@example.test", "ssh://ops@example.test:0", "ssh://ops@example.test:65536", "ssh://ops@example.test?secret=value", "ssh://ops:secret@example.test", "ssh://ops@example.test#secret", "ssh://example.test/%2e%2e", "ssh://example.test#"} {
		kind, address, disabled := endpointAddress(host)
		if disabled == "" || address != "" || kind != "" {
			t.Fatalf("unsafe metadata retained: %q %q %q %q", host, kind, address, disabled)
		}
	}
}

func TestRemoveConnectionProtectsActiveFreshAndStale(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock", "app": "ssh://app.example.test", "cli": "ssh://cli.example.test", "unused": "ssh://unused.example.test"}, current: "cli"}
	ep, err := ResolveEndpoint(ctx, r, "app", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := Docker{Exec: r, Endpoint: ep}
	rows, err := d.Connections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Connection{}
	for _, c := range rows {
		by[c.Name] = c
	}
	for _, n := range []string{"default", "app", "cli"} {
		if err = d.RemoveConnection(ctx, by[n]); err == nil {
			t.Fatalf("removed protected %s", n)
		}
	}
	r.contexts["unused"] = "ssh://replacement.example.test"
	if err = d.RemoveConnection(ctx, by["unused"]); err == nil {
		t.Fatal("removed stale")
	}
	r.contexts["unused"] = "ssh://unused.example.test"
	if err = d.RemoveConnection(ctx, by["unused"]); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.contexts["unused"]; ok {
		t.Fatal("not removed")
	}
	for _, a := range r.calls {
		if strings.Join(a, " ") == "context rm unused" {
			return
		}
	}
	t.Fatal("missing direct nonforce rm")
}

func TestCreateSSHConnectionLiteralValidation(t *testing.T) {
	ctx := context.Background()
	for _, in := range []SSHConnection{
		{Name: "lab", Host: "example.test", User: "ops", Port: "2222"},
		{Name: "ipv6", Host: "[2001:db8::1]", User: "ops", Port: "22"},
		{Name: "alias", Host: "lab_alias"},
	} {
		r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock"}, current: "default"}
		d := Docker{Exec: r}
		c, err := d.CreateConnection(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if c.Name != in.Name || c.Kind != "SSH" || c.Identity == "" {
			t.Fatal(c)
		}
		if r.current != "default" {
			t.Fatal("CLI active changed")
		}
		calls := len(r.calls)
		if _, err = d.CreateConnection(ctx, in); err == nil {
			t.Fatal("duplicate accepted")
		}
		for _, a := range r.calls[calls:] {
			if len(a) > 1 && a[1] == "create" {
				t.Fatal("duplicate write")
			}
		}
	}
	for _, in := range []SSHConnection{
		{Name: "-bad", Host: "example.test"}, {Name: "has space", Host: "example.test"}, {Name: "lab", Host: "-oProxyCommand=bad"},
		{Name: "lab", Host: "ssh://example.test"}, {Name: "lab", Host: "user:pass@example.test"}, {Name: "lab", Host: "example.test?x"},
		{Name: "lab", Host: "example.test#x"}, {Name: "lab", Host: " example.test"}, {Name: "lab", Host: "example.test\n"},
		{Name: "lab", Host: "example.test", User: "-root"}, {Name: "lab", Host: "example.test", User: "x:y"},
		{Name: "lab", Host: "example.test", Port: "0"}, {Name: "lab", Host: "example.test", Port: "65536"}, {Name: "lab", Host: "example.test", Port: "+22"},
		{Name: "lab", Host: "example.test", Port: "022"}, {Name: "lab", Host: "2001:db8::1"},
	} {
		r := &connectionRunner{contexts: map[string]string{}}
		_, err := (Docker{Exec: r}).CreateConnection(ctx, in)
		if err == nil || len(r.calls) != 0 {
			t.Fatalf("invalid literal accepted/contacted CLI: %+v %v %q", in, err, r.calls)
		}
	}
}

func TestConnectionsListConnectPinned(t *testing.T) {
	r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock", "lab": "ssh://ops@example.test:2222", "other": "tcp://example.test:2376", "secret": "ssh://ops:password@example.test"}, current: "default"}
	ep, err := ResolveEndpoint(context.Background(), r, "default", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := Docker{Exec: r, Endpoint: ep, Store: &Registry{Path: t.TempDir() + "/registry"}}
	rows, err := d.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatal(rows)
	}
	by := map[string]Connection{}
	for _, c := range rows {
		by[c.Name] = c
		if strings.Contains(c.Address, "password") {
			t.Fatal("secret leak")
		}
	}
	if by["default"].Kind != "Local" || !by["default"].Current || by["lab"].Kind != "SSH" || by["other"].Disabled == "" || by["secret"].Disabled == "" {
		t.Fatal(rows)
	}
	before, _ := json.Marshal(r.contexts)
	next, err := d.Connect(context.Background(), by["lab"])
	if err != nil {
		t.Fatal(err)
	}
	if next.Endpoint.Context != "lab" || !next.Endpoint.Remote() || next.Endpoint.Host != "" || d.Endpoint.Context != "default" || next.Store != d.Store || next.Exec != d.Exec {
		t.Fatal("not immutable/pinned", next)
	}
	if d.ActiveConnection().Name != "default" || d.ActiveConnection().Kind != "Local" {
		t.Fatal(d.ActiveConnection())
	}
	after, _ := json.Marshal(r.contexts)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("context changed")
	}
	r.contexts["lab"] = "ssh://changed.example.test"
	if _, err = d.Connect(context.Background(), by["lab"]); err == nil {
		t.Fatal("stale context accepted")
	}
}
