package docker

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMergedFailurePreservesDiagnostic(t *testing.T) {
	p := Process{Path: os.Args[0], Env: append(os.Environ(), "DOCKDOCK_TEST_CHILD=1", "GORACE=atexit_sleep_ms=0"), Timeout: 5 * time.Second}
	_, err := p.RunBounded(context.Background(), LogLimit, true, "-test.run=TestProcessBoundary", "--", "fail")
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("lost Docker log failure detail: %v", err)
	}
}
