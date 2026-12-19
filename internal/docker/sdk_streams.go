package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"time"

	"dockdock/internal/safetext"
	"github.com/moby/moby/client"
)

// logs reads a bounded snapshot; the inspect call determines framing, not payload sniffing.
func (s *sdkAdapter) logs(ctx context.Context, r Resource) (string, error) {
	if r.Kind != Containers {
		return "", fmt.Errorf("logs are only available for containers")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	inspected, err := s.client.ContainerInspect(ctx, r.Target, client.ContainerInspectOptions{})
	if err != nil {
		return "", err
	}
	if inspected.Container.Config == nil {
		return "", fmt.Errorf("incomplete container inspection")
	}
	stream, err := s.client.ContainerLogs(ctx, r.Target, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Tail: "200"})
	if err != nil {
		return "", err
	}
	defer stream.Close()
	var data []byte
	if inspected.Container.Config.Tty {
		data, err = io.ReadAll(io.LimitReader(stream, LogLimit+1))
		if err != nil {
			return "", err
		}
		if len(data) > LogLimit {
			return "", ErrOutputLimit
		}
	} else {
		var out bytes.Buffer
		for {
			var header [8]byte
			_, err = io.ReadFull(stream, header[:])
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", fmt.Errorf("invalid Docker log frame: %w", err)
			}
			if (header[0] != 1 && header[0] != 2) || header[1] != 0 || header[2] != 0 || header[3] != 0 {
				return "", fmt.Errorf("invalid Docker log frame")
			}
			n := binary.BigEndian.Uint32(header[4:])
			if uint64(n) > uint64(LogLimit-out.Len()) {
				return "", ErrOutputLimit
			}
			if _, err = io.CopyN(&out, stream, int64(n)); err != nil {
				return "", fmt.Errorf("invalid Docker log frame: %w", err)
			}
		}
		data = out.Bytes()
	}
	lines := strings.Split(strings.TrimSuffix(safetext.Safe(string(data)), "\n"), "\n")
	if len(lines) > 200 {
		lines = lines[len(lines)-200:]
	}
	return strings.Join(lines, "\n"), nil
}
