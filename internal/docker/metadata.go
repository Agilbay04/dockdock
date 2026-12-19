package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/moby/moby/client"
)

type Port struct {
	HostIP        string `json:"host_ip,omitempty"`
	HostPort      string `json:"host_port,omitempty"`
	ContainerPort string `json:"container_port"`
	Protocol      string `json:"protocol"`
}

type ContainerRef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

type ImageUsage struct {
	Known      bool           `json:"known"`
	Containers []ContainerRef `json:"containers,omitempty"`
}

type containerMetadata struct {
	ID      string
	Name    string
	ImageID string
	State   string
	Health  string
	Ports   map[string][]struct {
		HostIP   string `json:"HostIp"`
		HostPort string
	}
	Exposed map[string]json.RawMessage
}

// Neither health log output nor Config/labels/environment enters this snapshot.
const metadataHealthTemplate = `{{if index .State "Health"}}{{json (index (index .State "Health") "Status")}}{{else}}"no-healthcheck"{{end}}`

const metadataFormat = `{"ID":{{json .Id}},"Name":{{json .Name}},"ImageID":{{json .Image}},"State":{{json .State.Status}},"Health":` + metadataHealthTemplate + `,"Ports":{{json .NetworkSettings.Ports}},"Exposed":{{json .Config.ExposedPorts}}}`

func HealthEnum(s string) string {
	switch s {
	case "healthy", "unhealthy", "starting", "no-healthcheck":
		return s
	}
	return "unknown"
}

func (d Docker) containerMetadata(ctx context.Context, rows []Resource) (map[string]containerMetadata, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result := map[string]containerMetadata{}
	if len(rows) > 4096 {
		return result, fmt.Errorf("container metadata exceeds 4096-container bound")
	}
	if _, production := d.Exec.(Process); production {
		a, release, err := d.sdkClient()
		if err != nil {
			return result, err
		}
		defer release()
		for _, row := range rows {
			v, err := a.client.ContainerInspect(ctx, row.ID, client.ContainerInspectOptions{})
			if err != nil {
				return result, err
			}
			c := v.Container
			if c.ID != row.ID || c.Name == "" || !fullImageID(c.Image) || c.State == nil || c.Config == nil || c.NetworkSettings == nil || result[c.ID].ID != "" {
				return result, fmt.Errorf("incomplete/changed container metadata")
			}
			m := containerMetadata{ID: c.ID, Name: strings.TrimPrefix(c.Name, "/"), ImageID: c.Image, State: string(c.State.Status), Health: "no-healthcheck"}
			if c.State.Health != nil {
				m.Health = HealthEnum(string(c.State.Health.Status))
			}
			ports, err := json.Marshal(c.NetworkSettings.Ports)
			if err != nil {
				return result, err
			}
			if err = json.Unmarshal(ports, &m.Ports); err != nil {
				return result, err
			}
			exposed, err := json.Marshal(c.Config.ExposedPorts)
			if err != nil {
				return result, err
			}
			if err = json.Unmarshal(exposed, &m.Exposed); err != nil {
				return result, err
			}
			result[c.ID] = m
		}
		return result, nil
	}
	// Fixed-size argv batches, not one process per row. A single missing/changed
	// identity invalidates completeness; callers must never infer unused from it.
	for start := 0; start < len(rows); start += 64 {
		end := min(start+64, len(rows))
		args := []string{"container", "inspect", "--format", metadataFormat, "--"}
		expected := map[string]bool{}
		for _, r := range rows[start:end] {
			args = append(args, r.ID)
			expected[r.ID] = true
		}
		data, err := d.run(ctx, args...)
		if err != nil {
			return result, err
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		seen := map[string]bool{}
		for {
			var c containerMetadata
			err = dec.Decode(&c)
			if err == io.EOF {
				break
			}
			if err != nil {
				return result, fmt.Errorf("invalid container metadata")
			}
			if !expected[c.ID] || seen[c.ID] || c.Name == "" || !fullImageID(c.ImageID) {
				return result, fmt.Errorf("incomplete/changed container metadata")
			}
			c.Name = strings.TrimPrefix(c.Name, "/")
			c.Health = HealthEnum(c.Health)
			result[c.ID] = c
			seen[c.ID] = true
		}
		if len(seen) != len(expected) {
			return result, fmt.Errorf("partial container metadata")
		}
	}
	return result, nil
}

func fullImageID(id string) bool {
	if len(id) != 71 || !strings.HasPrefix(id, "sha256:") {
		return false
	}
	for _, c := range id[7:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func metadataPorts(c containerMetadata) ([]Port, error) {
	keys := map[string]bool{}
	for k := range c.Ports {
		keys[k] = true
	}
	for k := range c.Exposed {
		keys[k] = true
	}
	result := []Port{}
	for key := range keys {
		parts := strings.Split(key, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid port metadata")
		}
		bindings := c.Ports[key]
		if len(bindings) == 0 {
			result = append(result, Port{ContainerPort: parts[0], Protocol: parts[1]})
		}
		for _, b := range bindings {
			result = append(result, Port{HostIP: b.HostIP, HostPort: b.HostPort, ContainerPort: parts[0], Protocol: parts[1]})
		}
	}
	sort.Slice(result, func(i, j int) bool { return portText(result[i]) < portText(result[j]) })
	return result, nil
}

func portText(p Port) string {
	target := p.ContainerPort + "/" + p.Protocol
	if p.HostPort == "" {
		return target + " (exposed)"
	}
	return net.JoinHostPort(p.HostIP, p.HostPort) + "→" + target
}

func PortsText(r Resource) string {
	if !r.PortsKnown {
		return "Unknown"
	}
	if len(r.Ports) == 0 {
		return "None"
	}
	values := make([]string, len(r.Ports))
	for i, p := range r.Ports {
		values[i] = portText(p)
	}
	return strings.Join(values, ", ")
}

func UsageText(r Resource) string {
	if !r.Usage.Known {
		return "Unknown (incomplete snapshot)"
	}
	if len(r.Usage.Containers) == 0 {
		return "Unused"
	}
	return fmt.Sprintf("Used (%d)", len(r.Usage.Containers))
}

func (d Docker) enrichContainers(ctx context.Context, rows []Resource) []Resource {
	meta, err := d.containerMetadata(ctx, rows)
	return applyContainerMetadata(rows, meta, err)
}

func applyContainerMetadata(rows []Resource, meta map[string]containerMetadata, err error) []Resource {
	for i := range rows {
		rows[i].Health = "unknown"
		rows[i].Ports, rows[i].PortsKnown, rows[i].ImageID = nil, false, ""
		c, found := meta[rows[i].ID]
		if err != nil || !found {
			rows[i].MetadataError = "Container metadata unavailable/incomplete"
			continue
		}
		rows[i].MetadataError = ""
		rows[i].Health = c.Health
		rows[i].ImageID = c.ImageID
		ports, e := metadataPorts(c)
		if e == nil {
			rows[i].Ports = ports
			rows[i].PortsKnown = true
		} else {
			rows[i].MetadataError = e.Error()
		}
	}
	return rows
}

func (d Docker) enrichImageUsage(ctx context.Context, rows []Resource) []Resource {
	if _, production := d.Exec.(Process); production {
		containers, err := d.ListBase(ctx, Containers)
		var meta map[string]containerMetadata
		if err == nil {
			meta, err = d.containerMetadata(ctx, containers)
		}
		return applyImageUsage(rows, meta, err)
	}
	data, err := d.run(ctx, "container", "ls", "--all", "--no-trunc", "--format", "{{json .}}")
	var containers []Resource
	var meta map[string]containerMetadata
	if err == nil {
		containers, err = ParseResources(Containers, data)
	}
	if err == nil {
		meta, err = d.containerMetadata(ctx, containers)
	}
	return applyImageUsage(rows, meta, err)
}

func applyImageUsage(rows []Resource, meta map[string]containerMetadata, err error) []Resource {
	users := map[string][]ContainerRef{}
	if err == nil {
		for _, c := range meta {
			users[c.ImageID] = append(users[c.ImageID], ContainerRef{ID: c.ID, Name: c.Name, State: c.State})
		}
	}
	for id := range users {
		sort.Slice(users[id], func(a, b int) bool { return users[id][a].ID < users[id][b].ID })
	}
	for i := range rows {
		rows[i].Usage = ImageUsage{Known: err == nil && fullImageID(rows[i].ID)}
		if !rows[i].Usage.Known {
			rows[i].MetadataError = "Image usage unavailable/incomplete"
			continue
		}
		rows[i].MetadataError = ""
		rows[i].Usage.Containers = append([]ContainerRef(nil), users[rows[i].ID]...)
	}
	return rows
}
