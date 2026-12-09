package tui

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

func TestDirectoryHintExamplesFollowNativeOS(t *testing.T) {
	for goos, want := range map[string]string{"linux": "/home/alex/projects/demo-stack", "darwin": "/Users/alex/projects/demo-stack", "windows": `C:\Users\alex\projects\demo-stack`} {
		for _, create := range []bool{false, true} {
			hint := composeDirectoryHint(goos, create)
			lines := strings.Split(hint, "\n")
			if len(lines) != 3 || !strings.Contains(lines[0], want) {
				t.Fatal("wrong native example", goos, hint)
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > 66 {
					t.Fatal("hint clipped at minimum size", line)
				}
			}
		}
	}
}

func TestComposeDirectoryExamplesVisibleWithoutAutofillAtMinimumSize(t *testing.T) {
	for _, kind := range []string{"compose.local.attach", "compose.create", "compose.attach"} {
		t.Run(kind, func(t *testing.T) {
			d, p := editorFixture(t)
			m := NewModel(context.Background(), d, "fixture", d.Endpoint.Identity())
			m.width = 76
			m.height = 22
			m.section = docker.Compose
			r := docker.Resource{Kind: docker.Compose, Key: p.Name, ID: p.Name, Name: p.Name, Target: p.Name, Project: &p}
			m.rows[docker.Compose] = []docker.Resource{r}
			m.View()
			if kind == "compose.attach" {
				m.source = &composeEditor{picker: true, resource: r}
				m.attachSource()
			} else {
				for _, s := range specs(docker.Compose) {
					if s.kind == kind {
						m.openOperation(s, r)
					}
				}
			}
			if m.form == nil {
				t.Fatal("missing form")
			}
			for i, f := range m.form.spec.fields {
				if f.key == "directory" {
					m.form.focus = i
				}
			}
			text := ansi.Strip(m.View().Content)
			example := "/home/alex/projects/demo-stack"
			if runtime.GOOS == "darwin" {
				example = "/Users/alex/projects/demo-stack"
			}
			if runtime.GOOS == "windows" {
				example = `C:\Users\alex\projects\demo-stack`
			}
			for _, want := range []string{example, "no ~/$HOME expansion", "paste spaces", "[ Review ]", "[ Cancel ]"} {
				if !strings.Contains(text, want) {
					t.Fatal("missing visible directory help", want, text)
				}
			}
			if kind == "compose.create" && (!strings.Contains(text, "Parent must exist") || !strings.Contains(text, "target absent")) {
				t.Fatal("Create preconditions hidden", text)
			}
			if m.form.values["directory"] != "" {
				t.Fatal("example became input")
			}
			m.editForm("/example.test/demo stack")
			if m.form.values["directory"] != "/example.test/demo stack" {
				t.Fatal("spaces not accepted literally")
			}
		})
	}
}
