package docker

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// HostMetrics holds raw Linux CPU tick counters and host memory in bytes.
// CPU counters are cumulative, not percentages or container statistics.
type HostMetrics struct {
	CPUTotal, CPUIdle            uint64
	MemoryTotal, MemoryAvailable uint64
}

const hostMetricsLimit = 64 * 1024
const hostMetricsTimeout = 3 * time.Second

// ErrHostMetricsUnsupported marks endpoints that must not be periodically probed.
var ErrHostMetricsUnsupported = errors.New("host metrics unsupported")
var errHostMetricsUnavailable = errors.New("host metrics unavailable")

// HostMetrics samples the host selected by the captured Docker endpoint.
func (d Docker) HostMetrics(parent context.Context) (HostMetrics, error) {
	return d.hostMetrics(parent, runtime.GOOS, func(ctx context.Context) ([]byte, error) {
		return readHostMetricsFiles(ctx, func(path string) (io.ReadCloser, error) { return os.Open(path) })
	})
}

func (d Docker) hostMetrics(parent context.Context, goos string, localRead func(context.Context) ([]byte, error)) (HostMetrics, error) {
	ctx, cancel := context.WithTimeout(parent, hostMetricsTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return HostMetrics{}, err
	}
	address := d.Endpoint.Host
	if d.Endpoint.Context != "" {
		address = d.Endpoint.address
		if d.Endpoint.executionAddress != "" {
			address = d.Endpoint.executionAddress
		}
	}
	kind, _, disabled := endpointAddress(address)
	if disabled != "" {
		return HostMetrics{}, ErrHostMetricsUnsupported
	}
	if kind == "Local" {
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "unix" || u.Host != "" || !strings.HasPrefix(u.Path, "/") || goos != "linux" {
			return HostMetrics{}, ErrHostMetricsUnsupported
		}
		if d.Endpoint.Context != "" && d.Exec == nil {
			return HostMetrics{}, errHostMetricsUnavailable
		}
		if err := d.verify(ctx); err != nil {
			return HostMetrics{}, hostMetricsError(ctx, err)
		}
		if ctx.Err() != nil {
			return HostMetrics{}, ctx.Err()
		}
		if localRead == nil {
			return HostMetrics{}, errHostMetricsUnavailable
		}
		out, err := localRead(ctx)
		if ctx.Err() != nil {
			return HostMetrics{}, ctx.Err()
		}
		if err != nil {
			return HostMetrics{}, hostMetricsError(ctx, err)
		}
		return parseHostMetrics(out)
	}
	target, err := d.RemoteTarget()
	if kind != "SSH" || err != nil || d.Exec == nil {
		return HostMetrics{}, ErrHostMetricsUnsupported
	}
	if err = d.verify(ctx); err != nil {
		return HostMetrics{}, hostMetricsError(ctx, err)
	}
	if ctx.Err() != nil {
		return HostMetrics{}, ctx.Err()
	}
	runner := d.remoteExec
	if runner == nil {
		path, err := exec.LookPath("ssh")
		if err != nil {
			return HostMetrics{}, errHostMetricsUnavailable
		}
		runner = Process{Path: path, Env: DockerEnvironment(os.Environ()), Limit: hostMetricsLimit, Timeout: hostMetricsTimeout}
	}
	source := RemoteSource{Target: target}
	args := append([]string{"-o", "ConnectTimeout=3", "-o", "ConnectionAttempts=1"}, source.sshArgs(quoteRemote("cat", "--", "/proc/stat", "/proc/meminfo"))...)
	out, err := runner.Run(ctx, args...)
	if ctx.Err() != nil {
		return HostMetrics{}, ctx.Err()
	}
	if err != nil {
		return HostMetrics{}, hostMetricsError(ctx, err)
	}
	return parseHostMetrics(out)
}

func hostMetricsError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return errHostMetricsUnavailable
}

// readHostMetricsFiles bounds the combined bytes and lets the caller cancel
// even during an OS open/read. The worker only opens these two fixed proc files;
// every opened file is closed, including after a cancelled caller has left.
func readHostMetricsFiles(parent context.Context, open func(string) (io.ReadCloser, error)) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, hostMetricsTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		var out []byte
		for _, path := range []string{"/proc/stat", "/proc/meminfo"} {
			if err := ctx.Err(); err != nil {
				done <- result{err: err}
				return
			}
			f, err := open(path)
			if err != nil {
				done <- result{err: errHostMetricsUnavailable}
				return
			}
			if ctx.Err() != nil {
				_ = f.Close()
				done <- result{err: ctx.Err()}
				return
			}
			data, err := io.ReadAll(io.LimitReader(f, int64(hostMetricsLimit+1-len(out))))
			closeErr := f.Close()
			if err != nil || closeErr != nil || len(data)+len(out) > hostMetricsLimit {
				done <- result{err: errHostMetricsUnavailable}
				return
			}
			out = append(out, data...)
		}
		done <- result{out: out}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return r.out, r.err
	}
}

func parseHostMetrics(out []byte) (HostMetrics, error) {
	if len(out) == 0 || len(out) > hostMetricsLimit || out[len(out)-1] != '\n' {
		return HostMetrics{}, errHostMetricsUnavailable
	}
	var m HostMetrics
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "cpu":
			if seen[f[0]] || len(f) < 6 || len(f) > 11 {
				return HostMetrics{}, errHostMetricsUnavailable
			}
			seen[f[0]] = true
			var counters [10]uint64
			for i, value := range f[1:] {
				n, err := hostMetricsUint(value)
				if err != nil {
					return HostMetrics{}, errHostMetricsUnavailable
				}
				counters[i] = n
				// guest and guest_nice are already included in user and nice.
				if i < 8 {
					if n > ^uint64(0)-m.CPUTotal {
						return HostMetrics{}, errHostMetricsUnavailable
					}
					m.CPUTotal += n
				}
				if i == 3 || i == 4 {
					m.CPUIdle += n
				}
			}
			if counters[8] > counters[0] || counters[9] > counters[1] {
				return HostMetrics{}, errHostMetricsUnavailable
			}
		case "MemTotal:", "MemAvailable:":
			if seen[f[0]] || len(f) != 3 || f[2] != "kB" {
				return HostMetrics{}, errHostMetricsUnavailable
			}
			seen[f[0]] = true
			n, err := hostMetricsUint(f[1])
			if err != nil || n > ^uint64(0)/1024 {
				return HostMetrics{}, errHostMetricsUnavailable
			}
			if f[0] == "MemTotal:" {
				m.MemoryTotal = n * 1024
			} else {
				m.MemoryAvailable = n * 1024
			}
		}
	}
	if !seen["cpu"] || !seen["MemTotal:"] || !seen["MemAvailable:"] || m.CPUTotal == 0 || m.MemoryTotal == 0 || m.MemoryAvailable > m.MemoryTotal {
		return HostMetrics{}, errHostMetricsUnavailable
	}
	return m, nil
}

func hostMetricsUint(s string) (uint64, error) {
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errHostMetricsUnavailable
		}
	}
	return strconv.ParseUint(s, 10, 64)
}
