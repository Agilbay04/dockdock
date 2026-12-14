//go:build !unix && !windows

package docker

import "os/exec"

// No controlling-terminal isolation is promised on unsupported platforms.
func configureCapturedProcess(cmd *exec.Cmd) {}
