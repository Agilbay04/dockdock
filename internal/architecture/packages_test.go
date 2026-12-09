package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Keep the CLI entrypoint, Docker implementation and terminal UI independently
// owned; compilation additionally rejects cycles in this dependency graph.
func TestPackageBoundaries(t *testing.T) {
	for _, spec := range []struct {
		dir, declaration string
		forbidden        []string
	}{
		{"app", "RunCLI", []string{"os/exec"}},
		{"docker", "Docker", []string{"dockdock/internal/app", "dockdock/internal/tui", "charm.land/"}},
		{"tui", "NewModel", []string{"dockdock/internal/app"}},
	} {
		t.Run(spec.dir, func(t *testing.T) {
			dir := filepath.Join("..", spec.dir)
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("missing responsibility package: %v", err)
			}
			found := false
			for _, entry := range entries {
				if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
					continue
				}
				f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, entry.Name()), nil, 0)
				if err != nil {
					t.Fatal(err)
				}
				for _, im := range f.Imports {
					path, err := strconv.Unquote(im.Path.Value)
					if err != nil {
						t.Fatal(err)
					}
					for _, forbidden := range spec.forbidden {
						if strings.HasPrefix(path, forbidden) {
							t.Errorf("%s imports forbidden dependency %s", entry.Name(), path)
						}
					}
				}
				for _, d := range f.Decls {
					if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == spec.declaration {
						found = true
					}
					if gen, ok := d.(*ast.GenDecl); ok {
						for _, s := range gen.Specs {
							if ty, ok := s.(*ast.TypeSpec); ok && ty.Name.Name == spec.declaration {
								found = true
							}
						}
					}
				}
			}
			if !found {
				t.Errorf("%s must own %s", spec.dir, spec.declaration)
			}
		})
	}
}
