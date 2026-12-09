package tui

import (
	"context"
	"dockdock/internal/docker"
	"fmt"
	"strings"
	"testing"
)

var dashboardBenchmarkOutput string

func BenchmarkDashboardRender(b *testing.B) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width, m.height = 144, 42
	for i := 0; i < 24; i++ {
		id := fmt.Sprintf("%064x", i+1)
		m.rows[docker.Containers] = append(m.rows[docker.Containers], docker.Resource{Kind: docker.Containers, Key: id, ID: id, Target: id, Name: fmt.Sprintf("demo-service-%02d", i), State: "running", Summary: "example.test/demo:latest"})
	}
	frame := m.View().Content
	b.ReportMetric(float64(len(frame)), "bytes/frame")
	b.ReportMetric(float64(strings.Count(frame, "\x1b")), "escapes/frame")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dashboardBenchmarkOutput = m.View().Content
	}
}
