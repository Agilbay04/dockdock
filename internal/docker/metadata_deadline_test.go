package docker

import (
	"context"
	"testing"
	"time"
)

func TestMetadataSnapshotHasOverallDeadline(t *testing.T) {
	called := false
	d := Docker{Endpoint: Endpoint{Host: "unix:///example.test"}, Exec: runnerFunc(func(ctx context.Context, args ...string) ([]byte, error) {
		called = true
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 15*time.Second {
			t.Fatal("snapshot has no bounded overall deadline")
		}
		return nil, context.DeadlineExceeded
	})}
	d.containerMetadata(context.Background(), []Resource{{ID: "one"}})
	if !called {
		t.Fatal("snapshot not exercised")
	}
}
