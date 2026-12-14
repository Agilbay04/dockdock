package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The real Process boundary may inspect metadata while constructing an
// interactive command. This child serves only synthetic metadata, not Docker.
func TestMain(m *testing.M) {
	if metadata := os.Getenv("DOCKDOCK_CONNECTION_METADATA_CHILD"); metadata != "" {
		if reflect.DeepEqual(os.Args[1:], []string{"context", "inspect", "lab"}) {
			fmt.Print(metadata)
			os.Exit(0)
		}
		os.Exit(2)
	}
	os.Exit(m.Run())
}

func TestConnectedInteractiveHandoffUsesPinnedAddress(t *testing.T) {
	ctx := context.Background()
	approved := "ssh://ops@approved.example.test:2222"
	r := &connectionRunner{contexts: map[string]string{"lab": approved}}
	c, _, err := inspectConnection(ctx, r, "lab")
	if err != nil {
		t.Fatal(err)
	}
	next, err := (Docker{Exec: r}).Connect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := r.Run(ctx, "context", "inspect", "lab")
	if err != nil {
		t.Fatal(err)
	}
	next.Exec = Process{Path: os.Args[0], Env: append(os.Environ(), "DOCKDOCK_CONNECTION_METADATA_CHILD="+string(metadata), "GORACE=atexit_sleep_ms=0"), Timeout: 10 * time.Second}
	o := Operation{Draft: Draft{Kind: "container.exec", Endpoint: next.Endpoint.Identity()}, Interactive: true, Args: []string{"container", "exec", "--interactive", "--tty", "--", "sample", "sh"}}
	o.seal = operationSeal(o)
	cmd, err := next.Interactive(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]string{"--host", approved}, o.Args...)
	if !reflect.DeepEqual(cmd.Args[1:], want) {
		t.Fatalf("handoff argv %q; want %q", cmd.Args[1:], want)
	}
	// Construct only: never start an interactive process or contact a daemon.
}

func TestExistingContextNameSafetyGuards(t *testing.T) {
	for _, n := range []string{"-option", "qa+plus\n", "qa\x00plus", "qa plus", strings.Repeat("a", 256)} {
		r := &connectionRunner{contexts: map[string]string{n: "ssh://approved.example.test"}}
		d := Docker{Exec: r}
		if _, err := d.Connections(context.Background()); err == nil {
			t.Fatal("unsafe list name accepted")
		}
		r.calls = nil
		c := Connection{Name: n, Identity: "captured"}
		if _, err := d.Connect(context.Background(), c); err == nil {
			t.Fatal("unsafe connect name accepted")
		}
		if err := d.RemoveConnection(context.Background(), c); err == nil {
			t.Fatal("unsafe remove name accepted")
		}
		if len(r.calls) != 0 {
			t.Fatal("unsafe captured name reached executor")
		}
	}
}

func TestConnectErrorsDoNotExposeExecutorDetails(t *testing.T) {
	for _, stage := range []string{"check", "check-verify", "final-verify"} {
		t.Run(stage, func(t *testing.T) {
			ctx := context.Background()
			r := &connectionRunner{contexts: map[string]string{"lab": "ssh://approved.example.test"}}
			c, _, err := inspectConnection(ctx, r, "lab")
			if err != nil {
				t.Fatal(err)
			}
			inspections := 0
			run := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
				if a[0] == "context" {
					inspections++
					if (stage == "check-verify" && inspections == 2) || (stage == "final-verify" && inspections == 3) {
						return nil, fmt.Errorf("ProxyCommand https://proxy.example.test?token=private-token")
					}
					return r.Run(ctx, a...)
				}
				if stage == "check" {
					return nil, fmt.Errorf("ProxyCommand https://proxy.example.test?token=private-token")
				}
				return []byte("27.0"), nil
			})
			_, err = (Docker{Exec: run}).Connect(ctx, c)
			if err == nil || strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), "proxy.example.test") {
				t.Fatalf("unsafe connection error: %v", err)
			}
		})
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		r := &connectionRunner{contexts: map[string]string{"lab": "ssh://approved.example.test"}, versionErr: fmt.Errorf("private-token: %w", cause)}
		c, _, err := inspectConnection(context.Background(), r, "lab")
		if err != nil {
			t.Fatal(err)
		}
		_, err = (Docker{Exec: r}).Connect(context.Background(), c)
		if !errors.Is(err, cause) || strings.Contains(err.Error(), "private-token") {
			t.Fatalf("cancellation must remain identifiable without details: %v", err)
		}
	}
}

func TestExistingPlusContextListConnectRemove(t *testing.T) {
	ctx := context.Background()
	r := &connectionRunner{contexts: map[string]string{"qa+plus": "ssh://approved.example.test"}}
	d := Docker{Exec: r}
	rows, err := d.Connections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "qa+plus" {
		t.Fatal(rows)
	}
	next, err := d.Connect(ctx, rows[0])
	if err != nil {
		t.Fatal(err)
	}
	if next.Endpoint.Context != "qa+plus" {
		t.Fatal("wrong connection")
	}
	if err = d.RemoveConnection(ctx, rows[0]); err != nil {
		t.Fatal(err)
	}
	if len(r.contexts) != 0 {
		t.Fatal("context not removed")
	}
	found := false
	for _, args := range r.calls {
		if reflect.DeepEqual(args, []string{"context", "rm", "qa+plus"}) {
			found = true
		}
	}
	if !found {
		t.Fatal("missing literal non-force removal")
	}
}

// Model a metadata replacement after the last inspect, restored before the next
// inspect. The executor resolves --context at execution time, as Docker does.
func TestConnectPinsExecutionAcrossMetadataReplaceRestore(t *testing.T) {
	for _, approved := range []string{"ssh://ops@approved.example.test:2222", "unix:///approved.sock", "npipe:////./pipe/approved"} {
		t.Run(approved, func(t *testing.T) {
			ctx := context.Background()
			r := &connectionRunner{contexts: map[string]string{"lab": approved}}
			c, legacy, err := inspectConnection(ctx, r, "lab")
			if err != nil {
				t.Fatal(err)
			}
			var targets []string
			run := runnerFunc(func(ctx context.Context, a ...string) ([]byte, error) {
				if len(a) >= 2 && (a[0] == "--context" || a[0] == "--host") {
					r.contexts["lab"] = "ssh://replacement.example.test"
					target := a[1]
					if a[0] == "--context" {
						target = r.contexts[a[1]]
					}
					targets = append(targets, target)
					r.contexts["lab"] = approved
					return []byte("27.0"), nil
				}
				return r.Run(ctx, a...)
			})
			next, err := (Docker{Exec: run}).Connect(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = next.run(ctx, "container", "stop", "--", "sample"); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(targets, []string{approved, approved}) {
				t.Fatalf("executed targets %q; want approved address %q for check and later mutation", targets, approved)
			}
			if next.Endpoint.Host != "" || next.Endpoint.Identity() != legacy.Identity() {
				t.Fatal("named endpoint identity/Host changed")
			}
			if !reflect.DeepEqual(legacy.Args(), []string{"--context", "lab"}) {
				t.Fatal("legacy context launch changed")
			}
			if !reflect.DeepEqual(next.Endpoint.Args(), []string{"--host", approved}) {
				t.Fatal("handoff arguments are not pinned")
			}
			r.contexts["lab"] = "ssh://changed.example.test"
			if _, err = next.run(ctx, "version"); err == nil {
				t.Fatal("raw metadata change was not rejected")
			}
			if len(targets) != 2 {
				t.Fatal("executed after metadata change")
			}
		})
	}
}
