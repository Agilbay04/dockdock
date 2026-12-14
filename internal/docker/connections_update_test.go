package docker

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Edit-form prefill must round-trip validated SSH addresses exactly and refuse
// any address the form cannot reproduce byte-for-byte.
func TestSSHAddressFieldsPrefillRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		address string
		host    string
		user    string
		port    string
	}{
		{"ssh://admin@lab.example.test:2200", "lab.example.test", "admin", "2200"},
		{"ssh://lab.example.test", "lab.example.test", "", ""},
		{"ssh://ops@[2001:db8::1]:2222", "[2001:db8::1]", "ops", "2222"},
		{"ssh://[2001:db8::1]", "[2001:db8::1]", "", ""},
		{"ssh://lab_alias", "lab_alias", "", ""},
	} {
		in, ok := SSHAddressFields(tc.address)
		if !ok || in.Host != tc.host || in.User != tc.user || in.Port != tc.port {
			t.Fatalf("prefill %q: %+v %v", tc.address, in, ok)
		}
		got, err := ValidateSSHConnection(SSHConnection{Name: "validation", Host: in.Host, User: in.User, Port: in.Port})
		if err != nil || got != tc.address {
			t.Fatalf("round trip %q: %q %v", tc.address, got, err)
		}
	}
	for _, address := range []string{
		"unix:///var/run/docker.sock", "tcp://example.test:2376",
		"ssh://ops:secret@example.test", "ssh://example.test?token=x",
		"ssh://example.test#frag", "ssh://example.test/path", "ssh://-oProxyCommand=bad", "not a url",
	} {
		if in, ok := SSHAddressFields(address); ok {
			t.Fatalf("unsafe prefill accepted: %q %+v", address, in)
		}
	}
}

// Regression: '+'-named existing contexts keep their definition — the portable
// name validation cannot rewrite them and the name is immutable, so edits are
// refused (this version edits portable-name SSH contexts only).
func TestUpdateConnectionPlusNameRefused(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"qa+plus": "ssh://lab.example.test"}}
	d := Docker{Exec: r}
	c, _, err := inspectConnection(ctx, r, "qa+plus")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.UpdateConnection(ctx, c, SSHConnection{Name: "qa+plus", Host: "edited.example.test"}); err == nil {
		t.Fatal("plus-name edit accepted")
	}
	if len(r.calls) != 1 {
		t.Fatal("plus-name edit reached the CLI", r.calls)
	}
}

// Uncertain CLI outcomes are surfaced generically and never rolled back or
// echoed: exactly one metadata write attempt, no executor detail in errors.
func TestUpdateConnectionUncertainOutcomesNeverRollBack(t *testing.T) {
	ctx := context.Background()
	for _, outcome := range []string{"noop", "failed-after-write", "wrong-target"} {
		t.Run(outcome, func(t *testing.T) {
			r := &connectionRunner{contexts: map[string]string{"lab": "ssh://lab.example.test"}}
			c, _, err := inspectConnection(ctx, r, "lab")
			if err != nil {
				t.Fatal(err)
			}
			writes := 0
			run := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
				if len(a) > 1 && a[0] == "context" && a[1] == "update" {
					writes++
					if outcome == "noop" {
						return nil, nil
					}
					b, e := r.Run(ctx, a...)
					if outcome == "wrong-target" {
						r.contexts[a[2]] = "ssh://changed.example.test"
					}
					if outcome == "failed-after-write" {
						return nil, fmt.Errorf("untrusted ssh://ops:secret@example.test")
					}
					return b, e
				}
				return r.Run(ctx, a...)
			})
			_, err = (Docker{Exec: run}).UpdateConnection(ctx, c, SSHConnection{Name: "lab", Host: "edited.example.test"})
			if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "example.test") || writes != 1 {
				t.Fatal("unverified result, detail leak or rollback", err, writes)
			}
		})
	}
}

// Guards mirror RemoveConnection: default, app-active, non-SSH rows and stale
// captured definitions are refused before any metadata write; the captured
// name is immutable (context rename is not atomic).
func TestUpdateConnectionGuardsAndStaleRefused(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock", "app": "ssh://app.example.test", "spare": "unix:///demo.sock", "tcp": "tcp://example.test:2376", "lab": "ssh://lab.example.test"}, current: "default"}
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
	mutations := 0
	run := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
		if len(a) > 1 && a[1] == "update" {
			mutations++
		}
		return r.Run(ctx, a...)
	})
	d = Docker{Exec: run, Endpoint: ep}
	// default and app-active (hint: switch to Local first) are refused.
	for _, name := range []string{"default", "app"} {
		if _, err = d.UpdateConnection(ctx, by[name], SSHConnection{Name: name, Host: "edited.example.test"}); err == nil {
			t.Fatal("edited protected", name)
		}
	}
	// Local and unsupported transports are refused with a reason.
	for _, name := range []string{"spare", "tcp"} {
		if _, err = d.UpdateConnection(ctx, by[name], SSHConnection{Name: name, Host: "edited.example.test"}); err == nil {
			t.Fatal("edited non-SSH row", name)
		}
	}
	// NAME IMMUTABLE: any rename attempt is refused, never written.
	if _, err = d.UpdateConnection(ctx, by["lab"], SSHConnection{Name: "renamed", Host: "edited.example.test"}); err == nil {
		t.Fatal("rename accepted")
	}
	if mutations != 0 {
		t.Fatal("guarded edit wrote metadata", r.calls)
	}
	// Stale captured identity refuses without partial rollback.
	r.contexts["lab"] = "ssh://changed.example.test"
	if _, err = d.UpdateConnection(ctx, by["lab"], SSHConnection{Name: "lab", Host: "edited.example.test"}); err == nil {
		t.Fatal("stale edit accepted")
	}
	if mutations != 0 || r.contexts["lab"] != "ssh://changed.example.test" {
		t.Fatal("stale edit mutated metadata", mutations, r.contexts)
	}
}

// EDITABLE scope is Host/User/Port only: the context name is immutable in this
// version because context rename is not atomic in the Docker CLI.
func TestUpdateConnectionEditsMetadataAndRefreshesIdentity(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"default": "unix:///var/run/docker.sock", "lab": "ssh://ops@lab.example.test:2222"}, current: "default"}
	ep, err := ResolveEndpoint(ctx, r, "default", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := Docker{Exec: r, Endpoint: ep}
	c, _, err := inspectConnection(ctx, r, "lab")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := d.UpdateConnection(ctx, c, SSHConnection{Name: "lab", Host: "lab.example.test", User: "admin", Port: "2200"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "lab" || updated.Kind != "SSH" || updated.Address != "ssh://admin@lab.example.test:2200" || updated.Identity == "" {
		t.Fatal("wrong updated metadata", updated)
	}
	if updated.Identity == c.Identity {
		t.Fatal("endpoint change kept stale identity", updated.Identity)
	}
	literal := false
	for _, a := range r.calls {
		if reflect.DeepEqual(a, []string{"context", "update", "lab", "--docker", "host=ssh://admin@lab.example.test:2200"}) {
			literal = true
		}
		if len(a) > 0 && a[len(a)-1] == "--force" {
			t.Fatal("force semantics introduced", a)
		}
	}
	if !literal {
		t.Fatal("missing literal update argv", r.calls)
	}
	// Metadata-only edits never touch SSH material or server resources.
	if r.current != "default" {
		t.Fatal("CLI current context changed", r.current)
	}
	// Unchanged Host/User/Port keeps the captured identity stable.
	again, err := d.UpdateConnection(ctx, updated, SSHConnection{Name: "lab", Host: "lab.example.test", User: "admin", Port: "2200"})
	if err != nil {
		t.Fatal(err)
	}
	if again.Identity != updated.Identity {
		t.Fatal("unchanged edit changed identity", again.Identity, updated.Identity)
	}
}
