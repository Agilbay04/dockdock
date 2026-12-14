//go:build unix

package docker

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureCapturedProcess(cmd *exec.Cmd) {
	// A new session has no controlling terminal; SSH cannot fall back to /dev/tty.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		// Only our owned new process group; never the caller's terminal session.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
