package docker

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// These are low-level SDK operations, not authorization: callers must bind and
// revalidate the endpoint, immutable identity and resource state before use.
// They must also reconcile caches after success, error, or cancellation.
func sdkActionID(id string) error {
	if id == "" || strings.TrimSpace(id) != id || strings.ContainsAny(id, "/\\?#\x00\r\n") {
		return fmt.Errorf("unsafe or missing resource identity")
	}
	return nil
}

func (s *sdkAdapter) createContainer(ctx context.Context, name, image string, argv, env []string, exposed network.PortSet, bindings network.PortMap, mounts []mount.Mount) (string, error) {
	if name != "" {
		if err := sdkActionID(name); err != nil {
			return "", err
		}
	}
	if image == "" {
		return "", fmt.Errorf("container image is required")
	}
	cfg := &container.Config{
		Image:        image,
		Env:          env,
		Cmd:          argv,
		ExposedPorts: exposed,
	}
	hostCfg := &container.HostConfig{
		PortBindings: bindings,
		Mounts:       mounts,
	}
	res, err := s.client.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       name,
		Config:     cfg,
		HostConfig: hostCfg,
	})
	if err != nil {
		return "", err
	}
	return res.ID, nil
}

func (s *sdkAdapter) containerAction(ctx context.Context, verb, target, name string) error {
	if err := sdkActionID(target); err != nil {
		return err
	}
	switch verb {
	case "start":
		_, err := s.client.ContainerStart(ctx, target, client.ContainerStartOptions{})
		return err
	case "stop":
		timeout := 10
		_, err := s.client.ContainerStop(ctx, target, client.ContainerStopOptions{Timeout: &timeout})
		return err
	case "restart":
		timeout := 10
		_, err := s.client.ContainerRestart(ctx, target, client.ContainerRestartOptions{Timeout: &timeout})
		return err
	case "pause":
		_, err := s.client.ContainerPause(ctx, target, client.ContainerPauseOptions{})
		return err
	case "unpause":
		_, err := s.client.ContainerUnpause(ctx, target, client.ContainerUnpauseOptions{})
		return err
	case "rename":
		if err := sdkActionID(name); err != nil {
			return err
		}
		_, err := s.client.ContainerRename(ctx, target, client.ContainerRenameOptions{NewName: name})
		return err
	case "remove":
		_, err := s.client.ContainerRemove(ctx, target, client.ContainerRemoveOptions{Force: false, RemoveVolumes: false, RemoveLinks: false})
		return err
	default:
		return fmt.Errorf("unsupported container action %q", verb)
	}
}

func (s *sdkAdapter) createVolume(ctx context.Context, name, driver string) (client.VolumeCreateResult, error) {
	if err := sdkActionID(name); err != nil {
		return client.VolumeCreateResult{}, err
	}
	return s.client.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Driver: driver})
}
func (s *sdkAdapter) createVolumeWithOptions(ctx context.Context, name, driver string, options map[string]string) (client.VolumeCreateResult, error) {
	if err := sdkActionID(name); err != nil {
		return client.VolumeCreateResult{}, err
	}
	return s.client.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Driver: driver, DriverOpts: options})
}
func (s *sdkAdapter) createNetworkWithIPAM(ctx context.Context, name, driver string, internal, attachable bool, subnet, gateway string) (client.NetworkCreateResult, error) {
	if err := sdkActionID(name); err != nil {
		return client.NetworkCreateResult{}, err
	}
	options := client.NetworkCreateOptions{Driver: driver, Internal: internal, Attachable: attachable}
	if subnet != "" || gateway != "" {
		cfg := network.IPAMConfig{}
		if subnet != "" {
			prefix, err := netip.ParsePrefix(subnet)
			if err != nil {
				return client.NetworkCreateResult{}, fmt.Errorf("invalid subnet: %w", err)
			}
			cfg.Subnet = prefix
		}
		if gateway != "" {
			address, err := netip.ParseAddr(gateway)
			if err != nil {
				return client.NetworkCreateResult{}, fmt.Errorf("invalid gateway: %w", err)
			}
			cfg.Gateway = address
		}
		options.IPAM = &network.IPAM{Config: []network.IPAMConfig{cfg}}
	}
	return s.client.NetworkCreate(ctx, name, options)
}

func (s *sdkAdapter) removeVolume(ctx context.Context, name string) error {
	if err := sdkActionID(name); err != nil {
		return err
	}
	_, err := s.client.VolumeRemove(ctx, name, client.VolumeRemoveOptions{Force: false})
	return err
}
func (s *sdkAdapter) createNetwork(ctx context.Context, name, driver string, internal, attachable bool) (client.NetworkCreateResult, error) {
	if err := sdkActionID(name); err != nil {
		return client.NetworkCreateResult{}, err
	}
	return s.client.NetworkCreate(ctx, name, client.NetworkCreateOptions{Driver: driver, Internal: internal, Attachable: attachable})
}
func (s *sdkAdapter) removeNetwork(ctx context.Context, network string) error {
	if err := sdkActionID(network); err != nil {
		return err
	}
	if network == "bridge" || network == "host" || network == "none" {
		return fmt.Errorf("built-in network removal is forbidden")
	}
	inspected, err := s.client.NetworkInspect(ctx, network, client.NetworkInspectOptions{})
	if err != nil {
		return err
	}
	v := inspected.Network
	if v.ID != network || v.Name == "" || v.Driver == "" {
		return fmt.Errorf("network identity or metadata mismatch; removal refused")
	}
	if v.Name == "bridge" || v.Name == "host" || v.Name == "none" || v.Driver == "host" || v.Driver == "null" || v.Ingress || v.Options["com.docker.network.bridge.default_bridge"] == "true" {
		return fmt.Errorf("built-in network removal is forbidden")
	}
	_, err = s.client.NetworkRemove(ctx, v.ID, client.NetworkRemoveOptions{})
	return err
}
func (s *sdkAdapter) connectNetwork(ctx context.Context, network, container string, disconnect bool) error {
	if err := sdkActionID(network); err != nil {
		return err
	}
	if err := sdkActionID(container); err != nil {
		return err
	}
	if disconnect {
		_, err := s.client.NetworkDisconnect(ctx, network, client.NetworkDisconnectOptions{Container: container, Force: false})
		return err
	}
	_, err := s.client.NetworkConnect(ctx, network, client.NetworkConnectOptions{Container: container})
	return err
}
func (s *sdkAdapter) tagImage(ctx context.Context, source, target string) error {
	_, err := s.client.ImageTag(ctx, client.ImageTagOptions{Source: source, Target: target})
	return err
}
func (s *sdkAdapter) removeImage(ctx context.Context, target string) error {
	if _, err := reference.ParseAnyReference(target); err != nil {
		return fmt.Errorf("invalid image reference: %w", err)
	}
	_, err := s.client.ImageRemove(ctx, target, client.ImageRemoveOptions{Force: false, PruneChildren: false})
	return err
}
func (s *sdkAdapter) imageHistory(ctx context.Context, target string) (client.ImageHistoryResult, error) {
	if _, err := reference.ParseAnyReference(target); err != nil {
		return client.ImageHistoryResult{}, fmt.Errorf("invalid image reference: %w", err)
	}
	return s.client.ImageHistory(ctx, target)
}
