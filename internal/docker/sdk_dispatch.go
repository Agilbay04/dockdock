package docker

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"dockdock/internal/safetext"

	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

// sdkDispatcher connects approved operations to their endpoint-owned adapter.
// validate must perform the same endpoint, seal and live identity checks as
// Execute; the adapter must belong to that verified endpoint. invalidate reconciles caches
// even when a daemon mutation fails or is cancelled.
type sdkDispatcher struct {
	adapter    *sdkAdapter
	validate   func(context.Context, Operation) error
	invalidate func()
	resolve    sdkRegistryResolver
	// buildSolve permits exercising the dispatch/archive boundary without a daemon.
	// Production dispatch uses sdkBuildSolve when unset.
	buildSolve func(context.Context, *sdkTransport, string, string, string, sdkRegistryResolver) (string, error)
}

func (d sdkDispatcher) execute(ctx context.Context, o Operation) (string, bool, error) {
	switch o.Draft.Kind {
	case "container.create", "container.run", "container.pause", "container.unpause", "container.rename", "volume.create", "network.create", "network.connect", "network.disconnect", "image.tag", "image.pull", "image.push", "image.history", "image.build":
	default:
		return "", false, nil
	}
	if d.adapter == nil || d.validate == nil || d.invalidate == nil {
		return "", true, fmt.Errorf("SDK dispatcher requires adapter, validation and cache reconciliation")
	}
	if o.seal != operationSeal(o) {
		return "", true, fmt.Errorf("captured operation changed; confirm again")
	}
	if err := d.validate(ctx, o); err != nil {
		return "", true, err
	}
	defer d.invalidate()
	v, r := o.Draft.Values, o.Draft.Resource
	switch o.Draft.Kind {
	case "container.create", "container.run":
		argv, err := jsonArgs(v["argv"], "command argv")
		if err != nil {
			return "", true, err
		}
		ports, err := jsonArgs(v["ports"], "ports")
		if err != nil {
			return "", true, err
		}
		env, err := jsonArgs(v["env"], "environment")
		if err != nil {
			return "", true, err
		}
		mounts, err := jsonArgs(v["mounts"], "mounts")
		if err != nil {
			return "", true, err
		}
		exposed, bindings, err := parseSDKPortMappings(ports)
		if err != nil {
			return "", true, err
		}
		mountList, err := parseSDKMounts(mounts)
		if err != nil {
			return "", true, err
		}
		imageRef := v["image"]
		for _, g := range o.Guards {
			if g.Kind == "image" && g.ID != "" {
				imageRef = g.ID
				break
			}
		}
		id, err := d.adapter.createContainer(ctx, v["name"], imageRef, argv, env, exposed, bindings, mountList)
		if err != nil {
			return "", true, err
		}
		if o.Draft.Kind == "container.run" {
			if err := d.adapter.containerAction(ctx, "start", id, ""); err != nil {
				return id, true, err
			}
		}
		return id, true, nil
	case "container.pause":
		return "", true, d.adapter.containerAction(ctx, "pause", r.ID, "")
	case "container.unpause":
		return "", true, d.adapter.containerAction(ctx, "unpause", r.ID, "")
	case "container.rename":
		return "", true, d.adapter.containerAction(ctx, "rename", r.ID, v["name"])
	case "volume.create":
		options, err := jsonArgs(v["options"], "driver options")
		if err != nil {
			return "", true, err
		}
		opts := map[string]string{}
		for _, item := range options {
			k, val, ok := strings.Cut(item, "=")
			if !ok || k == "" {
				return "", true, fmt.Errorf("invalid driver option")
			}
			opts[k] = val
		}
		driver := v["driver"]
		if driver == "" {
			driver = "local"
		}
		result, err := d.adapter.createVolumeWithOptions(ctx, v["name"], driver, opts)
		return result.Volume.Name, true, err
	case "network.create":
		driver := v["driver"]
		if driver == "" {
			driver = "bridge"
		}
		result, err := d.adapter.createNetworkWithIPAM(ctx, v["name"], driver, v["internal"] == "true", false, v["subnet"], v["gateway"])
		return result.ID, true, err
	case "network.connect", "network.disconnect":
		id := ""
		for _, g := range o.Guards {
			if g.Kind == "container" {
				if id != "" {
					return "", true, fmt.Errorf("ambiguous container guard")
				}
				id = g.ID
			}
		}
		if id == "" {
			return "", true, fmt.Errorf("missing container guard")
		}
		return "", true, d.adapter.connectNetwork(ctx, r.ID, id, o.Draft.Kind == "network.disconnect")
	case "image.pull":
		return "", true, d.adapter.pullImage(ctx, v["reference"], d.resolve)
	case "image.push":
		// Push must name the tag in the registry. Validation detects earlier
		// changes, but Docker cannot atomically bind this push to r.ID.
		return "", true, d.adapter.pushImage(ctx, r.Target, d.resolve)
	case "image.history":
		history, err := d.adapter.imageHistory(ctx, r.ID)
		if err != nil {
			return "", true, err
		}
		var output strings.Builder
		for _, item := range history.Items {
			b, e := json.Marshal(struct{ ID, CreatedAt, Size string }{safetext.OneLine(item.ID), time.Unix(item.Created, 0).UTC().Format(time.RFC3339), fmt.Sprintf("%d B", item.Size)})
			if e != nil {
				return "", true, e
			}
			if output.Len()+len(b)+1 > OutputLimit {
				return "", true, ErrOutputLimit
			}
			if output.Len() > 0 {
				output.WriteByte('\n')
			}
			output.Write(b)
		}
		return output.String(), true, nil
	case "image.tag":
		return "", true, d.adapter.tagImage(ctx, r.ID, v["reference"])
	case "image.build":
		directory, dockerfile, err := capturedSDKBuildSource(o)
		if err != nil {
			return "", true, err
		}
		solve := d.buildSolve
		if solve == nil {
			solve = sdkBuildSolve
		}
		// Sources are the canonical paths fingerprinted at approval and
		// revalidated immediately above, not re-resolved caller input aliases.
		out, err := solve(ctx, d.adapter.transport, directory, dockerfile, v["tag"], d.resolve)
		return out, true, err
	}
	return "", true, fmt.Errorf("unsupported operation")
}

// capturedSDKBuildSource binds the SDK archive to the same ordered, sealed
// paths that Prepare fingerprints and presents in its canonical CLI arguments.
// Never re-resolve the caller's input aliases: they may now name another tree.
func capturedSDKBuildSource(o Operation) (string, string, error) {
	invalid := fmt.Errorf("invalid captured build sources or arguments; confirm again")
	if len(o.Sources) != 2 {
		return "", "", invalid
	}
	for _, source := range o.Sources {
		digest, err := hex.DecodeString(source.Digest)
		if err != nil || len(digest) != 32 || !filepath.IsAbs(source.Path) || filepath.Clean(source.Path) != source.Path || safetext.OneLine(source.Path) != source.Path {
			return "", "", invalid
		}
	}
	directory, dockerfile := o.Sources[0].Path, o.Sources[1].Path
	tag := o.Draft.Values["tag"]
	expected := []string{"image", "build", "--progress", "plain", "--tag", tag, "--file", dockerfile, "--", directory}
	if o.Draft.Values["directory"] != directory || o.Draft.Values["dockerfile"] != dockerfile || directory == dockerfile || atom(tag, "image tag") != nil || !slices.Equal(o.Args, expected) {
		return "", "", invalid
	}
	return directory, dockerfile, nil
}

func parseSDKPortMappings(ports []string) (network.PortSet, network.PortMap, error) {
	if len(ports) == 0 {
		return nil, nil, nil
	}
	exposed := make(network.PortSet, len(ports))
	bindings := make(network.PortMap, len(ports))
	for _, spec := range ports {
		var hostIP netip.Addr
		var hostPort, cPortStr string
		if idx := strings.LastIndex(spec, ":"); idx >= 0 {
			prefix := spec[:idx]
			cPortStr = spec[idx+1:]
			if strings.Contains(prefix, ":") {
				ipStr, hp, err := net.SplitHostPort(prefix)
				if err != nil {
					return nil, nil, fmt.Errorf("invalid port mapping %q: %w", spec, err)
				}
				if ipStr != "" {
					ip, err := netip.ParseAddr(ipStr)
					if err != nil {
						return nil, nil, fmt.Errorf("invalid host IP in port mapping %q: %w", spec, err)
					}
					hostIP = ip
				}
				hostPort = hp
			} else {
				hostPort = prefix
			}
		} else {
			cPortStr = spec
		}
		p, err := network.ParsePort(cPortStr)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid container port %q: %w", spec, err)
		}
		exposed[p] = struct{}{}
		bindings[p] = append(bindings[p], network.PortBinding{HostIP: hostIP, HostPort: hostPort})
	}
	return exposed, bindings, nil
}

func parseSDKMounts(specs []string) ([]mount.Mount, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	mounts := make([]mount.Mount, 0, len(specs))
	for _, spec := range specs {
		m := mount.Mount{Type: mount.TypeVolume}
		for _, part := range strings.Split(spec, ",") {
			k, val, hasVal := strings.Cut(part, "=")
			k = strings.ToLower(strings.TrimSpace(k))
			val = strings.TrimSpace(val)
			switch k {
			case "type":
				if !hasVal || val == "" {
					return nil, fmt.Errorf("mount type requires a value")
				}
				m.Type = mount.Type(val)
			case "source", "src":
				if !hasVal || val == "" {
					return nil, fmt.Errorf("mount source requires a value")
				}
				m.Source = val
			case "target", "dst", "destination":
				if !hasVal || val == "" {
					return nil, fmt.Errorf("mount target requires a value")
				}
				m.Target = val
			case "readonly", "ro":
				m.ReadOnly = true
				if hasVal {
					parsed, err := strconv.ParseBool(val)
					if err != nil {
						return nil, fmt.Errorf("invalid mount %s boolean %q", k, val)
					}
					m.ReadOnly = parsed
				}
			default:
				return nil, fmt.Errorf("unsupported mount option %q", k)
			}
		}
		if m.Target == "" {
			return nil, fmt.Errorf("mount %q missing target", spec)
		}
		mounts = append(mounts, m)
	}
	return mounts, nil
}
