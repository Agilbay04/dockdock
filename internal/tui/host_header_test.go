package tui

import (
	"context"
	"dockdock/internal/buildinfo"
	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestHostHeaderFitsCompactAndNormalStable(t *testing.T) {
	for _, width := range []int{76, 80, 120} {
		f := &metricsBackend{metrics: func(context.Context) (docker.HostMetrics, error) {
			return docker.HostMetrics{CPUTotal: 100, CPUIdle: 50, MemoryTotal: 16 << 30, MemoryAvailable: 12 << 30}, nil
		}}
		m := NewModel(context.Background(), f, "long endpoint name "+strings.Repeat("x", 100), "endpoint")
		m.width, m.height = width, 22
		m.transport = "ssh"
		m.metrics.cpuValid, m.metrics.memoryValid = true, true
		m.metrics.cpu = 12
		m.metrics.sample = docker.HostMetrics{MemoryTotal: 16 << 30, MemoryAvailable: 12 << 30}
		before := m.View()
		click := renderedClick(t, before, "3  Images")
		lines := strings.Split(ansi.Strip(before.Content), "\n")
		if len(lines) != 22 {
			t.Fatal("height changed")
		}
		for _, line := range lines {
			if ansi.StringWidth(line) != width {
				t.Fatalf("width %d: %q", width, line)
			}
		}
		for y, line := range strings.Split(buildinfo.HeaderLogo, "\n") {
			if !strings.Contains(lines[y], strings.TrimRight(line, " ")) {
				t.Fatalf("logo row %d: %q", y, lines[y])
			}
		}
		if !strings.Contains(lines[0], "dockdock "+buildinfo.DisplayVersion) || !strings.Contains(lines[0], "CONNECTED") {
			t.Fatal("title/state lost", lines[:3])
		}
		if !strings.Contains(lines[1], "ssh · long endpoint") {
			t.Fatal("endpoint lost", lines[:3])
		}
		if !strings.Contains(lines[2], "HOST") || !strings.Contains(lines[2], "▦ CPU 12%") || !strings.Contains(lines[2], "▤ RAM 4.0/16.0 GiB") {
			t.Fatal("host monitor missing", lines[:3])
		}
		if !strings.Contains(lines[3], "WORKSPACE") || !strings.Contains(lines[3], "Containers / OPERATE") {
			t.Fatal("body shifted", lines[3])
		}
		m.metrics.inFlight = true
		m.metrics.generation++
		// Identical readings preserve the entire rendered frame, including callbacks.
		m.metrics.hasPrevious = true
		m.metrics.previous = docker.HostMetrics{CPUTotal: 100, CPUIdle: 50}
		m.Update(hostMetricsMsg{endpoint: m.endpoint, generation: m.metrics.generation, sample: docker.HostMetrics{CPUTotal: 200, CPUIdle: 138, MemoryTotal: 16 << 30, MemoryAvailable: 12 << 30}})
		if after := m.View(); after.Content != before.Content {
			t.Fatal("unchanged metric frame changed")
		}
		m.Update(click())
		if m.section != docker.Images {
			t.Fatal("unchanged metric frame invalidated captured mouse callback")
		}
		m.Close()
	}
}
func TestHostMetricsHelpExplainsIndependentPolling(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	defer m.Close()
	m.SetRefreshInterval(0)
	help := m.helpText()
	for _, want := range []string{"HOST METRICS", "5s", "--refresh-interval=0", "resource"} {
		if !strings.Contains(help, want) {
			t.Fatalf("missing %q in help", want)
		}
	}
}
