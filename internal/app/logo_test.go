package app

import (
	"bytes"
	"context"
	"dockdock/internal/buildinfo"
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestAboutLogoIsDockerFreeForAllStreams(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		var out, stderr bytes.Buffer
		factory := func(context.Context, string) (docker.Docker, error) {
			t.Fatal("about accessed Docker")
			return docker.Docker{}, nil
		}
		if code := RunCLI(context.Background(), []string{"--about"}, &out, &stderr, terminal, factory); code != 0 || stderr.Len() != 0 || out.String() != buildinfo.Banner() {
			t.Fatalf("about: code=%d out=%q err=%q", code, out.String(), stderr.String())
		}
	}
	var out, stderr bytes.Buffer
	if RunCLI(context.Background(), []string{"--help"}, &out, &stderr, false, nil) != 0 || !strings.Contains(out.String(), "-about") {
		t.Fatal("help omits about", out.String())
	}
	for _, args := range [][]string{{"--about", "extra"}, {"--about", "--unknown"}, {"--about=invalid"}} {
		out.Reset()
		stderr.Reset()
		if code := RunCLI(context.Background(), args, &out, &stderr, false, nil); code != 2 || strings.Contains(out.String(), buildinfo.Logo) {
			t.Fatalf("invalid args accepted: %v code=%d output=%q", args, code, out.String())
		}
	}
}

func TestVersionLogoPreservesMachineProbe(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		var out, stderr bytes.Buffer
		factory := func(context.Context, string) (docker.Docker, error) {
			t.Fatal("version accessed Docker")
			return docker.Docker{}, nil
		}
		code := RunCLI(context.Background(), []string{"--version"}, &out, &stderr, terminal, factory)
		if code != 0 || stderr.Len() != 0 {
			t.Fatalf("code=%d stderr=%q", code, stderr.String())
		}
		if !terminal {
			if out.String() != "dockdock v1.0.1\n" {
				t.Fatalf("machine version changed: %q", out.String())
			}
		} else {
			if !strings.Contains(out.String(), "####++") || !strings.HasSuffix(out.String(), "dockdock v1.0.1\n") {
				t.Fatalf("missing interactive logo/version: %q", out.String())
			}
			for _, r := range out.String() {
				if r > 126 || (r < 32 && r != '\n') {
					t.Fatalf("non-ASCII/control logo: %q", r)
				}
			}
		}
	}
}
