//go:build !windows

package docker

import (
	"context"
	"fmt"
	"net"
)

func sdkDialNamedPipe(ctx context.Context, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("Windows named pipes are unavailable on this platform")
}
