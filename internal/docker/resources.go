package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"dockdock/internal/safetext"
)

type Section int

const (
	Containers Section = iota
	Images
	Volumes
	Networks
	Compose
)

func (s Section) String() string {
	if s < Containers || s > Compose {
		return "Unknown"
	}
	return []string{"Containers", "Images", "Volumes", "Networks", "Compose"}[s]
}

func (s Section) Command() string {
	if s < Containers || s > Networks {
		return ""
	}
	return []string{"container", "image", "volume", "network"}[s]
}

func ParseSection(s string) (Section, error) {
	for i := Containers; i <= Compose; i++ {
		if strings.EqualFold(s, i.String()) || s == i.Command() || (i == Compose && strings.EqualFold(s, "compose")) {
			return i, nil
		}
	}
	return Containers, fmt.Errorf("unknown section %q (containers, images, volumes, networks)", safetext.OneLine(s))
}

// Resource is a deliberately small whitelist. No labels, environment, credentials,
// mount contents or raw Docker inspection records are retained.
type Resource struct {
	Kind          Section         `json:"kind"`
	Key           string          `json:"key"`
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Target        string          `json:"target"`
	State         string          `json:"state,omitempty"`
	Summary       string          `json:"summary,omitempty"`
	Project       *ComposeProject `json:"project,omitempty"`
	Health        string          `json:"health,omitempty"`
	ImageID       string          `json:"image_id,omitempty"`
	Ports         []Port          `json:"ports,omitempty"`
	PortsKnown    bool            `json:"ports_known,omitempty"`
	Usage         ImageUsage      `json:"usage"`
	MetadataError string          `json:"metadata_error,omitempty"`
}

func ParseResources(s Section, data []byte) ([]Resource, error) {
	if len(data) > OutputLimit {
		return nil, ErrOutputLimit
	}
	if s < Containers || s > Networks {
		return nil, fmt.Errorf("invalid resource section")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	rows := []Resource{}
	seen := map[string]bool{}
	for {
		var raw map[string]json.RawMessage
		err := dec.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid Docker %s JSON: %w", s, err)
		}
		// Docker may add structured metadata. Decode only the string fields
		// used below; unknown fields never enter the retained resource.
		m := make(map[string]string)
		for _, field := range []string{"ID", "Names", "Image", "State", "Status", "Repository", "Tag", "Size", "Name", "Driver", "Scope"} {
			value, ok := raw[field]
			if !ok {
				continue
			}
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return nil, fmt.Errorf("invalid Docker %s JSON: field %s must be a string", s, field)
			}
			var text string
			if err := json.Unmarshal(value, &text); err != nil {
				return nil, fmt.Errorf("invalid Docker %s JSON: field %s: %w", s, field, err)
			}
			m[field] = text
		}
		r := Resource{Kind: s, ID: m["ID"]}
		switch s {
		case Containers:
			r.Name = m["Names"]
			r.Target = r.ID
			r.State = m["State"]
			r.Summary = m["Image"] + " · " + m["Status"]
		case Images:
			r.Name = m["Repository"] + ":" + m["Tag"]
			if m["Repository"] == "<none>" || m["Tag"] == "<none>" {
				r.Name = r.ID
			}
			r.Target = r.Name
			r.Summary = m["Size"]
		case Volumes:
			r.Name = m["Name"]
			r.ID = r.Name
			r.Target = r.Name
			r.Summary = m["Driver"]
		case Networks:
			r.Name = m["Name"]
			r.Target = r.ID
			r.Summary = m["Driver"] + " · " + m["Scope"]
		}
		if r.Name == "" || r.ID == "" || r.Target == "" {
			return nil, fmt.Errorf("Docker %s row missing identity", s)
		}
		r.Key = r.ID
		if s == Images {
			r.Key += "|" + r.Target
		}
		if seen[r.Key] {
			continue
		}
		seen[r.Key] = true
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, nil
}

// ListBase returns current base identities without container metadata I/O.
// Compose, Networks and Volumes already have complete list representations.
func (d Docker) ListBase(ctx context.Context, s Section) (result []Resource, listErr error) {
	finish := d.performance().begin(phaseBaseList)
	defer func() { finish(listErr) }()
	epoch := d.baseEpoch()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if s == Compose {
		return d.composeProjects(ctx)
	}
	if s < Containers || s > Networks {
		return nil, fmt.Errorf("invalid section")
	}
	// Process is the production executor. Test executors retain the CLI fixture
	// path; a failed SDK request must never fall back to a different transport.
	if _, production := d.Exec.(Process); production {
		adapter, release, err := d.sdkClient()
		if err != nil {
			return nil, err
		}
		defer release()
		var rows []Resource
		switch s {
		case Containers:
			rows, err = adapter.listContainers(ctx)
		case Images:
			rows, err = adapter.listImages(ctx)
		case Volumes:
			rows, err = adapter.listVolumes(ctx)
		case Networks:
			rows, err = adapter.listNetworks(ctx)
		}
		if err != nil {
			return nil, err
		}
		if s == Containers {
			d.rememberBase(rows, epoch)
		}
		return rows, nil
	}
	args := []string{s.Command(), "ls"}
	if s == Containers {
		args = append(args, "--all")
	}
	if s != Volumes {
		args = append(args, "--no-trunc")
	}
	args = append(args, "--format", "{{json .}}")
	b, err := d.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	rows, err := ParseResources(s, b)
	if err != nil {
		return nil, err
	}
	if s == Containers {
		d.rememberBase(rows, epoch)
	}
	if s == Containers || s == Images {
		for i := range rows {
			rows[i].Health = "unknown"
			rows[i].MetadataError = "Metadata pending"
		}
	}
	return rows, nil
}

// List preserves synchronous bounded list behavior for existing callers.
func (d Docker) List(ctx context.Context, s Section) ([]Resource, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	rows, err := d.ListBase(ctx, s)
	if err != nil {
		return nil, err
	}
	if s == Containers {
		rows = d.enrichContainers(ctx, rows)
	}
	if s == Images {
		rows = d.enrichImageUsage(ctx, rows)
	}
	return rows, nil
}
