package docker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

func OpenDocker(ctx context.Context, explicit string) (Docker, error) {
	path, err := exec.LookPath("docker")
	if err != nil {
		return Docker{}, fmt.Errorf("Docker CLI unavailable: install docker and ensure it is on PATH")
	}
	env := os.Environ()
	resolver := Process{Path: path, Env: env}
	ep, err := ResolveEndpoint(ctx, resolver, explicit, env)
	if err != nil {
		return Docker{}, err
	}
	return Docker{Exec: Process{Path: path, Env: DockerEnvironment(env)}, Endpoint: ep, reads: &readState{}, sdk: &sdkSession{}}, nil
}
