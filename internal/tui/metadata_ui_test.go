package tui

import (
	"context"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestMetadataDashboardAndDetail(t *testing.T) {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width = 180
	m.height = 42
	r := fixtureRows()[0]
	r.State = "running"
	r.Health = "unhealthy"
	r.PortsKnown = true
	r.Ports = []docker.Port{{HostIP: "::1", HostPort: "8080", ContainerPort: "80", Protocol: "tcp"}}
	m.rows[docker.Containers] = []docker.Resource{r}
	text := m.View().Content
	for _, want := range []string{"HEALTH", "PORTS", "● running", "unhealthy", "8080"} {
		if !strings.Contains(text, want) {
			t.Fatal("missing", want)
		}
	}
	d := docker.Docker{Exec: &recordingRunner{output: []byte(`{"ID":"abc123","Name":"demo","Status":"running"}`)}, Endpoint: docker.Endpoint{Host: "unix:///example.test"}}
	text, err := d.Detail(context.Background(), r)
	if err != nil || !strings.Contains(text, "Health: unhealthy") || !strings.Contains(text, "[::1]:8080") {
		t.Fatal(text, err)
	}
}
