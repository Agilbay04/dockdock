package docker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/moby/moby/client"

	"dockdock/internal/safetext"
)

func (e Endpoint) Identity() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(e.Context+"\x00"+e.Host+fmt.Sprintf("%x", e.fingerprint))))
}

// Action is a value copy, captured before the prompt. Refresh never rewrites it.
type Action struct {
	Verb     string
	Resource Resource
	Endpoint string
}

func NewAction(verb string, r Resource, endpoint string) (Action, error) {
	a := Action{Verb: verb, Resource: r, Endpoint: endpoint}
	if r.Kind < Containers || r.Kind > Networks || r.Target == "" || r.ID == "" || r.Name == "" || safetext.OneLine(r.Name) != r.Name || safetext.OneLine(r.Target) != r.Target {
		return a, fmt.Errorf("unsafe or missing resource identity; mutation refused")
	}
	if verb != "remove" {
		if r.Kind != Containers || verb != "start" && verb != "stop" && verb != "restart" {
			return a, fmt.Errorf("unsupported action")
		}
	} else {
		// Exact-tag removal rechecks the ID immediately before removal, but
		// Docker offers no atomic expected-ID condition on that request.
		if r.Kind == Containers && r.State != "exited" && r.State != "created" && r.State != "dead" {
			return a, fmt.Errorf("refusing to remove a running/unknown-state container; stop it first")
		}
		if r.Kind == Networks && (r.Name == "bridge" || r.Name == "host" || r.Name == "none") {
			return a, fmt.Errorf("built-in network removal is forbidden")
		}
	}
	return a, nil
}

// Match the former Process default, with one budget for verification,
// inspection and mutation rather than a fresh timeout for each request.
const sdkMutationTimeout = 15 * time.Second

func (d Docker) Mutate(ctx context.Context, a Action) error {
	if a.Endpoint != d.Endpoint.Identity() {
		return fmt.Errorf("confirmation endpoint mismatch; action cancelled")
	}
	if _, err := NewAction(a.Verb, a.Resource, a.Endpoint); err != nil {
		return err
	}
	r := a.Resource
	if _, production := d.Exec.(Process); production {
		ctx, cancel := context.WithTimeout(ctx, sdkMutationTimeout)
		defer cancel()
		if err := d.verify(ctx); err != nil {
			return err
		}
		s, release, err := d.sdkClient()
		if err != nil {
			return err
		}
		defer release()
		if a.Verb == "remove" && r.Kind == Containers {
			v, err := s.client.ContainerInspect(ctx, r.Target, client.ContainerInspectOptions{})
			if err != nil {
				return err
			}
			if v.Container.ID != r.ID || v.Container.State == nil || v.Container.State.Running {
				return fmt.Errorf("refusing to remove running or changed container")
			}
		}
		if a.Verb == "remove" && r.Kind == Images {
			v, err := s.client.ImageInspect(ctx, r.Target)
			if err != nil {
				return err
			}
			if v.ID != r.ID {
				return fmt.Errorf("image reference changed since confirmation; refresh and retry")
			}
		}
		defer d.InvalidateReadCache()
		switch r.Kind {
		case Containers:
			return s.containerAction(ctx, a.Verb, r.Target, "")
		case Images:
			return s.removeImage(ctx, r.Target)
		case Volumes:
			return s.removeVolume(ctx, r.Target)
		case Networks:
			return s.removeNetwork(ctx, r.Target)
		}
		return fmt.Errorf("unsupported action")
	}
	if a.Verb == "remove" && r.Kind == Containers {
		b, err := d.run(ctx, "container", "inspect", "--format", "{{json .State.Running}}", "--", r.Target)
		if err != nil {
			return err
		}
		var running bool
		if err = json.Unmarshal(b, &running); err != nil {
			return fmt.Errorf("cannot verify stopped state: %w", err)
		}
		if running {
			return fmt.Errorf("refusing to remove running container")
		}
	}
	if a.Verb == "remove" && r.Kind == Images {
		b, err := d.run(ctx, "image", "inspect", "--format", "{{json .Id}}", "--", r.Target)
		if err != nil {
			return err
		}
		var id string
		if err = json.Unmarshal(b, &id); err != nil {
			return err
		}
		if id != r.ID {
			return fmt.Errorf("image reference changed since confirmation; refresh and retry")
		}
	}
	verb := a.Verb
	if verb == "remove" {
		verb = "rm"
	}
	args := []string{r.Kind.Command(), verb}
	if verb == "stop" || verb == "restart" {
		args = append(args, "--timeout", "10")
	}
	args = append(args, "--", r.Target)
	_, err := d.run(ctx, args...)
	return err
}
