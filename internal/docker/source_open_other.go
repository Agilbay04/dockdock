//go:build !unix

package docker

import "os"

// Non-Unix targets retain the rooted open and the caller's descriptor identity
// checks. Unix FIFO/nonblocking flags do not exist on those platforms; native
// Windows filesystem and permission behavior remain a separate verification gate.
func openFingerprintFile(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
