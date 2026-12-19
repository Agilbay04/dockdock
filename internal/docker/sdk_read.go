package docker

import (
	"context"
	"dockdock/internal/safetext"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/docker/go-units"
	"github.com/moby/moby/client"
)

func (s *sdkAdapter) detail(ctx context.Context, r Resource) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var fields map[string]any
	switch r.Kind {
	case Containers:
		result, err := s.client.ContainerInspect(ctx, r.Target, client.ContainerInspectOptions{})
		if err != nil {
			return "", err
		}
		v := result.Container
		if v.Config == nil || v.State == nil {
			return "", fmt.Errorf("incomplete container inspection")
		}
		fields = map[string]any{"ID": v.ID, "Name": v.Name, "Image": v.Config.Image, "Status": v.State.Status, "ExitCode": v.State.ExitCode, "Created": v.Created}
	case Images:
		v, err := s.client.ImageInspect(ctx, r.Target)
		if err != nil {
			return "", err
		}
		fields = map[string]any{"ID": v.ID, "Tags": v.RepoTags, "Created": v.Created, "Architecture": v.Architecture, "OS": v.Os, "Size": v.Size}
	case Volumes:
		result, err := s.client.VolumeInspect(ctx, r.Target, client.VolumeInspectOptions{})
		if err != nil {
			return "", err
		}
		v := result.Volume
		fields = map[string]any{"Name": v.Name, "Driver": v.Driver, "Scope": v.Scope, "Mountpoint": v.Mountpoint}
	case Networks:
		result, err := s.client.NetworkInspect(ctx, r.Target, client.NetworkInspectOptions{})
		if err != nil {
			return "", err
		}
		v := result.Network
		fields = map[string]any{"ID": v.ID, "Name": v.Name, "Driver": v.Driver, "Scope": v.Scope, "Internal": v.Internal, "Attachable": v.Attachable}
	default:
		return "", fmt.Errorf("invalid resource")
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	text, err := whitelistJSON(data, detailFields[r.Kind])
	if err != nil {
		return "", err
	}
	if r.Kind == Containers {
		text += "\nHealth: " + HealthEnum(r.Health) + "\nPorts: " + PortsText(r)
	}
	if r.Kind == Images {
		text += "\nUsage: " + UsageText(r)
		for _, c := range r.Usage.Containers {
			text += "\nContainer: " + c.Name + " · " + c.State + " · " + c.ID
		}
	}
	if r.MetadataError != "" {
		text += "\n" + r.MetadataError
	}
	return safetext.Safe(text), nil
}

func sdkSortRows(rows []Resource) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].Name < rows[j].Name
	})
}

func (s *sdkAdapter) listImages(ctx context.Context) ([]Resource, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.client.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, err
	}
	rows := make([]Resource, 0)
	seen := map[string]bool{}
	for _, item := range result.Items {
		if item.ID == "" {
			return nil, fmt.Errorf("Docker Images row missing identity")
		}
		tags := item.RepoTags
		if len(tags) == 0 {
			tags = []string{item.ID}
		}
		for _, tag := range tags {
			if tag == "" || tag == "<none>:<none>" {
				tag = item.ID
			}
			key := item.ID + "|" + tag
			if seen[key] {
				continue
			}
			seen[key] = true
			rows = append(rows, Resource{Kind: Images, Key: key, ID: item.ID, Name: tag, Target: tag, Summary: units.HumanSize(float64(item.Size)), Health: "unknown", MetadataError: "Metadata pending"})
		}
	}
	sdkSortRows(rows)
	return rows, nil
}
func (s *sdkAdapter) listVolumes(ctx context.Context) ([]Resource, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.client.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, err
	}
	rows := make([]Resource, 0)
	seen := map[string]bool{}
	for _, item := range result.Items {
		if item.Name == "" {
			return nil, fmt.Errorf("Docker Volumes row missing identity")
		}
		if seen[item.Name] {
			continue
		}
		seen[item.Name] = true
		rows = append(rows, Resource{Kind: Volumes, Key: item.Name, ID: item.Name, Name: item.Name, Target: item.Name, Summary: item.Driver})
	}
	sdkSortRows(rows)
	return rows, nil
}
func (s *sdkAdapter) listNetworks(ctx context.Context) ([]Resource, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.client.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, err
	}
	rows := make([]Resource, 0)
	seen := map[string]bool{}
	for _, item := range result.Items {
		if item.ID == "" || item.Name == "" {
			return nil, fmt.Errorf("Docker Networks row missing identity")
		}
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		rows = append(rows, Resource{Kind: Networks, Key: item.ID, ID: item.ID, Name: item.Name, Target: item.ID, Summary: item.Driver + " · " + item.Scope})
	}
	sdkSortRows(rows)
	return rows, nil
}
