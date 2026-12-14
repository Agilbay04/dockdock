package docker

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteComposeRequiresExplicitLocalBinding(t *testing.T) {
	d, p, r := discoveredFixture(t)
	d.Endpoint = Endpoint{Host: "ssh://ops@example.test"}
	p.Endpoint = d.Endpoint.Identity()
	rows, err := d.List(context.Background(), Compose)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	p = *rows[0].Project
	// A daemon path that happens to exist locally remains untrusted.
	if strings.Contains(SourceAvailability(p, 0), "available locally. Preview") || !strings.Contains(rows[0].Summary, "Attach") {
		t.Fatal("remote path reported as authorized", SourceAvailability(p, 0), rows[0].Summary)
	}
	if doc, err := d.OpenComposeFile(context.Background(), p, 0); err == nil || doc != nil {
		t.Fatal("read daemon path without local binding")
	}
	resource := rows[0]
	if _, err = d.Prepare(context.Background(), Draft{Kind: "compose.up", Endpoint: d.Endpoint.Identity(), Resource: resource}); err == nil {
		t.Fatal("prepared unbound remote files")
	}
	p.Registered = true
	if _, err = d.OpenComposeFile(context.Background(), p, 0); err == nil {
		t.Fatal("Registered boolean became authority")
	}
	p.Registered = false
	resource.Project = &p
	files, _ := json.Marshal(p.Files)
	o, err := d.Prepare(context.Background(), Draft{Kind: "compose.attach", Endpoint: d.Endpoint.Identity(), Resource: resource, Values: map[string]string{"directory": p.Directory, "files": string(files)}})
	if err != nil {
		t.Fatal("explicit Attach refused", err)
	}
	if _, err = d.Execute(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows, err = d.List(context.Background(), Compose)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	bound := *rows[0].Project
	doc, err := d.OpenComposeFile(context.Background(), bound, 0)
	if err != nil {
		t.Fatal("explicit mapping not honored", err)
	}
	op, err := d.Prepare(context.Background(), Draft{Kind: "compose.up", Endpoint: d.Endpoint.Identity(), Resource: rows[0]})
	if err != nil {
		t.Fatal(err)
	}
	// Remove authority after capture: Save and Execute must revalidate before reads.
	d.Store = &Registry{Path: filepath.Join(t.TempDir(), "absent.json")}
	if _, err = d.SaveComposeFile(context.Background(), *doc, doc.Text); err == nil {
		t.Fatal("save accepted removed binding")
	}
	if _, err = d.Execute(context.Background(), op); err == nil {
		t.Fatal("execute accepted removed binding")
	}
	_ = r
}
