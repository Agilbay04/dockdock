package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestDockdockBranding(t *testing.T) {
	var out, stderr bytes.Buffer
	if RunCLI(context.Background(), []string{"--version"}, &out, &stderr, false, nil) != 0 || out.String() != "dockdock v1.0.1\n" {
		t.Fatal(out.String(), stderr.String())
	}
	out.Reset()
	RunCLI(context.Background(), []string{"--help"}, &out, &stderr, false, nil)
	if !strings.Contains(out.String(), "Usage: dockdock") {
		t.Fatal(out.String())
	}
}
