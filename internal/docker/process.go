package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"dockdock/internal/safetext"
)

var ErrOutputLimit = errors.New("Docker output exceeded safety byte limit")

const OutputLimit = 2 * 1024 * 1024

const LogLimit = 128 * 1024

// Process executes argv directly; it never invokes a shell. A fresh process and
// timeout are used per request. The environment is captured at launch.
type Process struct {
	Path    string
	Env     []string
	Limit   int
	Timeout time.Duration
	perf    *performance // nil disables memory-only boundary measurements
}

type boundedBuffer struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (b *boundedBuffer) Len() int { return b.buf.Len() }

func (b *boundedBuffer) String() string { return b.buf.String() }

func (b *boundedBuffer) Bytes() []byte { return b.buf.Bytes() }

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	left := b.limit - b.Len()
	if left < n {
		b.exceeded = true
		p = p[:max(0, left)]
	}
	b.buf.Write(p)
	return n, nil
}

var credentialURL = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^\s/@]+@`)

func CleanError(s string) string {
	return safetext.OneLine(credentialURL.ReplaceAllString(s, "${1}[redacted]@"))
}

func (p Process) RunWithBudget(ctx context.Context, budget time.Duration, limit int, combined bool, args ...string) ([]byte, error) {
	p.Timeout = budget
	return p.RunBounded(ctx, limit, combined, args...)
}

func (p Process) Run(parent context.Context, args ...string) ([]byte, error) {
	return p.RunBounded(parent, p.Limit, false, args...)
}

func (p Process) RunBounded(parent context.Context, byteLimit int, combined bool, args ...string) ([]byte, error) {
	return p.runInput(parent, nil, byteLimit, combined, args...)
}

// RunInput uses the same bounded capture, session isolation and cancellation
// policy as Run. Source contents stay in memory, never in a transfer file.
func (p Process) RunInput(parent context.Context, input []byte, args ...string) ([]byte, error) {
	if len(input) > remoteWireLimit {
		return nil, ErrOutputLimit
	}
	return p.runInput(parent, input, p.Limit, false, args...)
}

func (p Process) runInput(parent context.Context, input []byte, byteLimit int, combined bool, args ...string) (output []byte, runErr error) {
	finish := p.perf.begin(phaseProcess)
	defer func() { finish(runErr) }()
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	limit := byteLimit
	if limit <= 0 {
		limit = OutputLimit
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Path, args...)
	cmd.Stdin = bytes.NewReader(input)
	// Captured requests must never prompt through askpass or /dev/tty. Keep
	// agent/key configuration intact; interactive handoff uses a separate path.
	env := p.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, "SSH_ASKPASS_REQUIRE=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "SSH_ASKPASS_REQUIRE=never")
	configureCapturedProcess(cmd)
	cmd.WaitDelay = 200 * time.Millisecond
	out := &boundedBuffer{limit: limit}
	stderr := &boundedBuffer{limit: min(limit, 32*1024)}
	cmd.Stdout = out
	cmd.Stderr = stderr
	if combined {
		cmd.Stderr = out
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("Docker command cancelled/timed out: %w", ctx.Err())
	}
	if out.exceeded || stderr.exceeded {
		return nil, ErrOutputLimit
	}
	if err != nil {
		var ex *exec.Error
		if errors.As(err, &ex) || errors.Is(err, exec.ErrNotFound) || errors.Is(err, exec.ErrDot) {
			return nil, fmt.Errorf("Docker CLI unavailable: %w", err)
		}
		var pathErr interface{ Timeout() bool }
		if errors.As(err, &pathErr) && out.Len() == 0 && stderr.Len() == 0 {
			return nil, fmt.Errorf("Docker CLI unavailable: %w", err)
		}
		msg := CleanError(stderr.String())
		if combined {
			msg = CleanError(out.String())
		}
		if msg == "" {
			msg = CleanError(err.Error())
		}
		return nil, fmt.Errorf("Docker failed (check daemon availability and socket permissions): %s", msg)
	}
	return out.Bytes(), nil
}
