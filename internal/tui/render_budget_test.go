package tui

import (
	"context"
	"dockdock/internal/docker"
	"fmt"
	"runtime"
	"testing"
)

func TestDashboardRenderAllocationBudget(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width, m.height = 144, 42
	for i := 0; i < 24; i++ {
		id := fmt.Sprintf("%064x", i+1)
		m.rows[docker.Containers] = append(m.rows[docker.Containers], docker.Resource{Kind: docker.Containers, Key: id, ID: id, Target: id, Name: fmt.Sprintf("demo-service-%02d", i), State: "running"})
	}
	m.View()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := 0; i < 3; i++ {
		m.View()
	}
	runtime.ReadMemStats(&after)
	if allocated := (after.TotalAlloc - before.TotalAlloc) / 3; allocated > 4<<20 {
		t.Fatalf("dashboard allocated %d bytes/frame, budget %d", allocated, 4<<20)
	}
}
