package docker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"dockdock/internal/safetext"
)

type Executor interface {
	Run(context.Context, ...string) ([]byte, error)
}

// Endpoint has no public JSON representation; only Banner may be rendered.
type Endpoint struct {
	Context     string
	Host        string
	fingerprint [32]byte
}

func (e Endpoint) Args() []string {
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
	return e, nil
}

type Docker struct {
	Exec     Executor
	Endpoint Endpoint
	Store    *Registry
}

func (d Docker) verify(ctx context.Context) error {
	if d.Endpoint.Context != "" {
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
