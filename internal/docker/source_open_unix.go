//go:build unix

package docker

import (
	"os"
	"syscall"
)

// Open without following a final symlink or waiting for a FIFO/device writer.
// The caller must still fstat and compare the captured regular-file identity
// before reading: flags are not a substitute for those checks.
func openFingerprintFile(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
}
