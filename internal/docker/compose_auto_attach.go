package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"
)

// ComposeAttachAvailability governs the ordinary Attach directory entry point.
// Explicit selected-project local associations do not use this policy.
func (d Docker) ComposeAttachAvailability() string {
	if !d.Endpoint.Remote() {
		return ""
	}
	if d.Endpoint.Context == "" && d.ActiveConnection().Kind == "SSH" {
		return "Attach directory requires a named SSH Docker context, not DOCKER_HOST; use Connections"
	}
	if _, err := d.RemoteTarget(); err != nil {
		return "Attach directory needs a local connection or a supported named SSH Docker context"
	}
	return ""
}

func validateServerFiles(dir string, files []string) error {
	if _, err := validateRemotePath(dir); err != nil {
		return fmt.Errorf("server directory must be a clean absolute POSIX path")
	}
	if len(files) == 0 || len(files) > 16 {
		return fmt.Errorf("select 1–16 explicit server Compose files")
	}
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		if _, err := validateRemotePath(f); err != nil || !strings.HasPrefix(f, dir+"/") {
			return fmt.Errorf("server Compose paths must be clean literal paths inside the project directory")
		}
		if seen[f] {
			return fmt.Errorf("duplicate server Compose file")
		}
		seen[f] = true
	}
	return nil
}

func (d Docker) prepareServerAttach(parent context.Context, draft Draft) (Operation, error) {
	o := Operation{Draft: draft, Budget: 30 * time.Second}
	ctx, cancel := context.WithTimeout(parent, o.Budget)
	defer cancel()
	if reason := d.ComposeAttachAvailability(); reason != "" {
		return o, fmt.Errorf("%s", reason)
	}
	target, err := d.RemoteTarget()
	if err != nil {
		return o, err
	}
	d = d.pinRemoteComposeDiscovery()
	dir := draft.Values["directory"]
	files, err := jsonArgs(draft.Values["files"], "Server Compose files")
	if err != nil {
		return o, err
	}
	for i, f := range files {
		if f == "" {
			return o, fmt.Errorf("server Compose file name must not be empty")
		}
		if !strings.HasPrefix(f, "/") {
			files[i] = dir + "/" + f
		}
	}
	p := ComposeProject{Name: draft.Values["name"], Directory: dir, Files: files, Endpoint: d.Endpoint.Identity(), Registered: true, SourceScope: ComposeSourceServer}
	if err = validateProjectMetadata(p); err != nil {
		return o, err
	}
	store, err := d.registry()
	if err != nil {
		return o, err
	}
	// Capture state before either network read; a writer during proof cannot
	// become part of the approval. Execute compares under the publication lock.
	if o.RegistryState, err = registryState(store); err != nil {
		return o, err
	}
	if err = d.requireUnusedComposeName(ctx, p.Name); err != nil {
		return o, err
	}
	proof, err := d.proveServerAttach(ctx, p)
	if err != nil {
		return o, err
	}
	o.ServerProof = proof
	o.Project = &p
	host := target.Host
	if target.Port != "" {
		host = net.JoinHostPort(strings.Trim(host, "[]"), target.Port)
	}
	if target.User != "" {
		host = target.User + "@" + host
	}
	o.Preview = []string{"SSH server: " + host + " (" + target.Name + ")", "Project: " + p.Name, "Server directory: " + dir, "Server files (in order): " + strings.Join(files, ", "), "Private metadata only. No upload, server write or Docker changes."}
	return o, nil
}

func (d Docker) proveServerAttach(ctx context.Context, p ComposeProject) (json.RawMessage, error) {
	if d.Exec == nil || p.Endpoint != d.Endpoint.Identity() || p.SourceScope != ComposeSourceServer {
		return nil, fmt.Errorf("server Attach authority unavailable")
	}
	if err := validateProjectMetadata(p); err != nil {
		return nil, err
	}
	if err := d.verify(ctx); err != nil {
		return nil, err
	}
	target, err := d.RemoteTarget()
	if err != nil {
		return nil, err
	}
	runner, err := d.remoteRunner()
	if err != nil {
		return nil, err
	}
	s := RemoteSource{Target: target, exec: runner}
	reply, err := s.helper(ctx, map[string]any{"op": "probe", "directory": p.Directory, "files": p.Files})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("Cannot verify existing regular files on the server: %w", err)
	}
	var versions []struct {
		Chain [][2]uint64
		File  []json.Number
	}
	if len(reply.Content) != 0 || len(reply.Version) > 64*1024 || json.Unmarshal(reply.Version, &versions) != nil || len(versions) != len(p.Files) {
		return nil, fmt.Errorf("invalid server file proof")
	}
	for _, v := range versions {
		if len(v.Chain) == 0 || len(v.File) != 9 {
			return nil, fmt.Errorf("invalid server file proof")
		}
	}
	return reply.Version, nil
}

func (d Docker) executeServerAttach(ctx context.Context, o Operation) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := d.validateOperation(ctx, o); err != nil {
		return "", err
	}
	proof, err := d.proveServerAttach(ctx, *o.Project)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(proof, o.ServerProof) {
		return "", fmt.Errorf("server Compose files changed since review; review again")
	}
	// Daemon discovery is point-in-time; do it after the server proof, and
	// compare private registry state atomically with publication below.
	if err = d.pinRemoteComposeDiscovery().requireUnusedComposeName(ctx, o.Project.Name); err != nil {
		return "", err
	}
	if err = d.verify(ctx); err != nil {
		return "", err
	}
	store, err := d.registry()
	if err != nil {
		return "", err
	}
	if err = store.registerApproved(ctx, *o.Project, o.RegistryState, true); err != nil {
		return "", err
	}
	d.InvalidateReadCache()
	return "Attached existing server files to " + o.Project.Name + "; private metadata only", nil
}
