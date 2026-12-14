//go:build windows

package docker

import (
	"os/exec"
	"syscall"
)

func configureCapturedProcess(cmd *exec.Cmd) {
	// Do not inherit a console for captured SSH prompts. CommandContext still
	// cancels the direct child; Windows descendant termination is not guaranteed.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
