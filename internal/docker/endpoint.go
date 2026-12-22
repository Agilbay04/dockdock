package docker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"dockdock/internal/safetext"
)

type Executor interface {
	Run(context.Context, ...string) ([]byte, error)
}

// Endpoint has no public JSON representation; only Banner may be rendered.
type Endpoint struct {
	Context          string
	Host             string
	fingerprint      [32]byte
	transport        string // Private: preserve named-context Identity/registry namespace.
	address          string
	executionAddress string // Set only by Connect after validating Local/SSH metadata.
	implicitDefault  bool   // Only ResolveEndpoint may authorize the startup offer.
}

// Remote fails closed for unknown transports. Only local sockets are local.
func (e Endpoint) Remote() bool {
	if e.Context != "" {
		return e.transport != "Local"
	}
	kind, _, _ := endpointAddress(e.Host)
	return kind != "Local"
}

func (e Endpoint) Args() []string {
	if e.executionAddress != "" {
		return []string{"--host", e.executionAddress}
	}
	if e.Context != "" {
		return []string{"--context", e.Context}
	}
	return []string{"--host", e.Host}
}

func (e Endpoint) Banner() string {
	if e.Context != "" {
		return safetext.OneLine(e.Context)
	}
	return "DOCKER_HOST override"
}

func DockerEnvironment(env []string) []string {
	out := []string{}
	for _, s := range env {
		if !strings.HasPrefix(s, "DOCKER_CONTEXT=") && !strings.HasPrefix(s, "DOCKER_HOST=") {
			out = append(out, s)
		}
	}
	return out
}

func ResolveEndpoint(ctx context.Context, r Executor, explicit string, env []string) (Endpoint, error) {
	values := map[string]string{}
	for _, v := range env {
		k, val, ok := strings.Cut(v, "=")
		if ok {
			values[k] = val
		}
	}
	e := Endpoint{Context: explicit}
	if e.Context == "" {
		e.Context = values["DOCKER_CONTEXT"]
	}
	if e.Context == "" && values["DOCKER_HOST"] != "" {
		e.Host = values["DOCKER_HOST"]
		return e, nil
	}
	if e.Context == "" {
		b, err := r.Run(ctx, "context", "show")
		if err != nil {
			return e, err
		}
		e.Context = strings.TrimSpace(string(b))
	}
	if e.Context == "" {
		return e, fmt.Errorf("Docker context is empty")
	}
	b, err := r.Run(ctx, "context", "inspect", e.Context)
	if err != nil {
		return e, err
	}
	e.fingerprint = sha256.Sum256(b)
	var rows []struct {
		Endpoints struct{ Docker struct{ Host string } }
	}
	if json.Unmarshal(b, &rows) == nil && len(rows) == 1 {
		e.transport, e.address, _ = endpointAddress(rows[0].Endpoints.Docker.Host)
	}
	e.implicitDefault = explicit == "" && values["DOCKER_CONTEXT"] == "" && values["DOCKER_HOST"] == "" && e.Context == "default" && e.transport == "Local"
	return e, nil
}

// ShouldOfferLastConnection preserves launch intent even for explicit default.
// Endpoint literals and session-created endpoints are not implicit launches.
func (d Docker) ShouldOfferLastConnection() bool { return d.Endpoint.implicitDefault }

type Docker struct {
	Exec     Executor
	Endpoint Endpoint
	Store    *Registry
	reads    *readState // Session-only display snapshots; never mutation authority.
	sdk      *sdkSession
	// Test seams for the remote OpenSSH channel; nil selects the real sftp/ssh.
	remoteTransfer Executor
	remoteExec     Executor
}

func (d Docker) verify(ctx context.Context) error {
	if d.Endpoint.Context != "" {
		if d.Exec == nil {
			return fmt.Errorf("pinned Docker context unavailable")
		}
		b, err := d.Exec.Run(ctx, "context", "inspect", d.Endpoint.Context)
		if err != nil {
			return err
		}
		if sha256.Sum256(b) != d.Endpoint.fingerprint {
			return fmt.Errorf("pinned Docker context definition changed; restart dockdock")
		}
	}
	return nil
}

func (d Docker) run(ctx context.Context, args ...string) ([]byte, error) {
	if err := d.verify(ctx); err != nil {
		return nil, err
	}
	return d.Exec.Run(ctx, append(d.Endpoint.Args(), args...)...)
}

func (d Docker) Check(ctx context.Context) error {
	_, err := d.run(ctx, "version", "--format", "{{.Server.Version}}")
	return err
}
