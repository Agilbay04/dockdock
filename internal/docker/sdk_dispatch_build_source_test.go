package docker

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPrepareBuildSealsCanonicalSourceValues(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlink fixture unavailable: %v", err)
	}
	ep := Endpoint{Host: "unix:///fixture-build"}
	d := Docker{Endpoint: ep, Exec: &recordingRunner{}}
	original := map[string]string{"directory": alias, "tag": "example.test/approved:built"}
	o, err := d.Prepare(context.Background(), Draft{Kind: "image.build", Endpoint: ep.Identity(), Values: original})
	if err != nil {
		t.Fatal(err)
	}
	if o.Draft.Values["directory"] != root || o.Draft.Values["dockerfile"] != filepath.Join(root, "Dockerfile") {
		t.Fatalf("build execution values not bound to canonical sources: %v", o.Draft.Values)
	}
	if original["directory"] != alias || original["dockerfile"] != "" {
		t.Fatal("Prepare mutated caller's draft")
	}
	if o.seal != operationSeal(o) {
		t.Fatal("canonical values were changed after sealing")
	}
}

func TestSDKBuildDispatchRejectsMalformedCapturedSource(t *testing.T) {
	mutations := map[string]func(*Operation){
		"context-value":    func(o *Operation) { o.Draft.Values["directory"] = "/unapproved" },
		"dockerfile-value": func(o *Operation) { o.Draft.Values["dockerfile"] = "/unapproved/Dockerfile" },
		"missing":          func(o *Operation) { o.Sources = nil },
		"extra":            func(o *Operation) { o.Sources = append(o.Sources, o.Sources[0]) },
		"reversed":         func(o *Operation) { o.Sources[0], o.Sources[1] = o.Sources[1], o.Sources[0] },
		"empty-digest":     func(o *Operation) { o.Sources[0].Digest = "" },
		"invalid-digest":   func(o *Operation) { o.Sources[1].Digest = strings.Repeat("z", 64) },
		"short-digest":     func(o *Operation) { o.Sources[1].Digest = "ab" },
		"relative-context": func(o *Operation) { o.Sources[0].Path = "project"; o.Args[9] = "project" },
		"unclean-context": func(o *Operation) {
			p := o.Sources[0].Path + string(filepath.Separator) + "."
			o.Sources[0].Path = p
			o.Args[9] = p
		},
		"relative-dockerfile": func(o *Operation) { o.Sources[1].Path = "Dockerfile"; o.Args[7] = "Dockerfile" },
		"same-path":           func(o *Operation) { o.Sources[1] = o.Sources[0]; o.Args[7] = o.Sources[0].Path },
		"missing-args":        func(o *Operation) { o.Args = nil },
		"extra-args":          func(o *Operation) { o.Args = append(o.Args, "--no-cache") },
		"context-arg":         func(o *Operation) { o.Args[9] = "/unapproved" },
		"dockerfile-arg":      func(o *Operation) { o.Args[7] = "/unapproved/Dockerfile" },
		"tag-arg":             func(o *Operation) { o.Args[5] = "example.test/other:built" },
		"tag-value":           func(o *Operation) { o.Draft.Values["tag"] = "example.test/other:built" },
	}
	for label, mutate := range mutations {
		t.Run(label, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
				t.Fatal(err)
			}
			ep := Endpoint{Host: "unix:///fixture-build"}
			docker := Docker{Endpoint: ep, Exec: &recordingRunner{}}
			o, err := docker.Prepare(context.Background(), Draft{Kind: "image.build", Endpoint: ep.Identity(), Values: map[string]string{"directory": root, "tag": "example.test/approved:built"}})
			if err != nil {
				t.Fatal(err)
			}
			mutate(&o)
			// Re-seal to exercise shape validation independently of the ordinary
			// caller-tampering seal check (which is tested separately below).
			o.seal = operationSeal(o)
			solved := false
			d := sdkDispatcher{adapter: &sdkAdapter{}, validate: func(context.Context, Operation) error { return nil }, invalidate: func() {}, buildSolve: func(context.Context, *sdkTransport, string, string, string, sdkRegistryResolver) (string, error) {
				solved = true
				return "", nil
			}}
			_, handled, err := d.execute(context.Background(), o)
			if !handled || err == nil || solved {
				t.Fatalf("malformed source dispatched: handled=%v solved=%v err=%v", handled, solved, err)
			}
		})
	}
}

func TestSDKBuildDispatchPreservesSourceAndApprovalGuards(t *testing.T) {
	for _, field := range []string{"directory", "dockerfile", "tag", "args", "sources", "changed-source"} {
		t.Run(field, func(t *testing.T) {
			root := t.TempDir()
			recipe := filepath.Join(root, "Dockerfile")
			if err := os.WriteFile(recipe, []byte("FROM scratch\n"), 0600); err != nil {
				t.Fatal(err)
			}
			ep := Endpoint{Host: "unix:///fixture-build"}
			docker := Docker{Endpoint: ep, Exec: &recordingRunner{}}
			o, err := docker.Prepare(context.Background(), Draft{Kind: "image.build", Endpoint: ep.Identity(), Values: map[string]string{"directory": root, "tag": "example.test/approved:built"}})
			if err != nil {
				t.Fatal(err)
			}
			switch field {
			case "args":
				o.Args[5] = "example.test/unapproved:built"
			case "sources":
				o.Sources[0].Digest = strings.Repeat("a", 64)
			case "changed-source":
				if err := os.WriteFile(recipe, []byte("FROM scratch\nLABEL changed=true\n"), 0600); err != nil {
					t.Fatal(err)
				}
			default:
				o.Draft.Values[field] = "unapproved"
			}
			solved := false
			dispatch := sdkDispatcher{adapter: &sdkAdapter{}, validate: docker.validateOperation, invalidate: func() {}, buildSolve: func(context.Context, *sdkTransport, string, string, string, sdkRegistryResolver) (string, error) {
				solved = true
				return "", nil
			}}
			_, handled, err := dispatch.execute(context.Background(), o)
			if !handled || err == nil || solved {
				t.Fatalf("changed source/approval accepted: handled=%v solved=%v err=%v", handled, solved, err)
			}
			if field != "changed-source" && !strings.Contains(err.Error(), "captured operation changed") {
				t.Fatalf("wrong seal rejection: %v", err)
			}
			if field == "changed-source" && !strings.Contains(err.Error(), "local source changed") {
				t.Fatalf("wrong source rejection: %v", err)
			}
		})
	}
}

// Exercise Prepare, production operation validation and dispatch, replacing only
// the remote BuildKit solve with its actual context/archive producer. No daemon
// or synthetic archive is involved.
func TestSDKBuildDispatchUsesApprovedSourceAfterAliasRetarget(t *testing.T) {
	for _, ancestor := range []bool{false, true} {
		for _, retarget := range []bool{false, true} {
			for _, recipe := range []string{"default", "custom", "external"} {
				label := "directory"
				if ancestor {
					label = "ancestor"
				}
				if retarget {
					label += "-retarget"
				} else {
					label += "-unchanged"
				}
				t.Run(label+"/"+recipe, func(t *testing.T) {
					ctx := context.Background()
					base := t.TempDir()
					approved := filepath.Join(base, "approved", "project")
					replacement := filepath.Join(base, "replacement", "project")
					recipeName := "Dockerfile"
					if recipe == "custom" {
						recipeName = "recipe.build"
					}
					for _, root := range []string{approved, replacement} {
						if err := os.MkdirAll(root, 0700); err != nil {
							t.Fatal(err)
						}
						marker := "approved"
						if root == replacement {
							marker = "replacement"
						}
						for name, data := range map[string]string{"marker": marker, recipeName: "FROM scratch\nLABEL source=" + marker + "\n"} {
							if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
								t.Fatal(err)
							}
						}
					}
					alias := filepath.Join(base, "alias")
					oldTarget, newTarget := approved, replacement
					input := alias
					if ancestor {
						oldTarget = filepath.Dir(approved)
						newTarget = filepath.Dir(replacement)
						input = filepath.Join(alias, "project")
					}
					if err := os.Symlink(oldTarget, alias); err != nil {
						t.Skipf("symlink fixture unavailable: %v", err)
					}
					values := map[string]string{"directory": input, "tag": "example.test/approved:built"}
					expectedDockerfile := filepath.Join(approved, recipeName)
					if recipe == "custom" {
						values["dockerfile"] = recipeName
					}
					if recipe == "external" {
						expectedDockerfile = filepath.Join(base, "external.build")
						if err := os.WriteFile(expectedDockerfile, []byte("FROM scratch\nLABEL source=external\n"), 0600); err != nil {
							t.Fatal(err)
						}
						values["dockerfile"] = expectedDockerfile
					}
					ep := Endpoint{Host: "unix:///fixture-build"}
					docker := Docker{Endpoint: ep, Exec: &recordingRunner{}}
					o, err := docker.Prepare(ctx, Draft{Kind: "image.build", Endpoint: ep.Identity(), Values: values})
					if err != nil {
						t.Fatal(err)
					}
					wantArgs := []string{"image", "build", "--progress", "plain", "--tag", "example.test/approved:built", "--file", expectedDockerfile, "--", approved}
					if !reflect.DeepEqual(o.Args, wantArgs) || len(o.Sources) != 2 || o.Sources[0].Path != approved || o.Sources[1].Path != expectedDockerfile {
						t.Fatalf("incorrect approved source: %+v", o)
					}
					if retarget {
						if err := os.Remove(alias); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(newTarget, alias); err != nil {
							t.Fatal(err)
						}
					}
					solved := false
					dispatch := sdkDispatcher{adapter: &sdkAdapter{}, validate: docker.validateOperation, invalidate: func() {}, buildSolve: func(ctx context.Context, _ *sdkTransport, directory, dockerfile, tag string, _ sdkRegistryResolver) (string, error) {
						solved = true
						archive, filename, err := sdkBuildContext(ctx, directory, dockerfile)
						if err != nil {
							return "", err
						}
						defer archive.Close()
						contents := map[string]string{}
						tr := tar.NewReader(archive)
						for {
							h, e := tr.Next()
							if e == io.EOF {
								break
							}
							if e != nil {
								return "", e
							}
							data, e := io.ReadAll(tr)
							if e != nil {
								return "", e
							}
							contents[h.Name] = string(data)
						}
						if contents["marker"] != "approved" {
							t.Errorf("unapproved project archived: marker=%q", contents["marker"])
						}
						wantRecipe := "FROM scratch\nLABEL source=approved\n"
						if recipe == "external" {
							wantRecipe = "FROM scratch\nLABEL source=external\n"
						}
						if contents[filename] != wantRecipe {
							t.Errorf("unapproved Dockerfile archived: filename=%q contents=%q", filename, contents[filename])
						}
						if tag != "example.test/approved:built" {
							t.Errorf("tag changed: %q", tag)
						}
						return "archive inspected", nil
					}}
					output, handled, err := dispatch.execute(ctx, o)
					if err != nil || !handled || !solved || output != "archive inspected" {
						t.Fatalf("approved alias build failed: handled=%v solved=%v output=%q err=%v", handled, solved, output, err)
					}
				})
			}
		}
	}
}
