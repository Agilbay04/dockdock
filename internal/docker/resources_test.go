package docker

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestResourceJSONIgnoresUnknownMetadata(t *testing.T) {
	input := `{"ID":"abc123","Names":"demo-web","Image":"example.test/demo:latest","State":"running","Status":"Up 2 minutes","Platform":{"architecture":"amd64","os":"linux"},"UnknownArray":["metadata",{"nested":true}],"UnknownNumber":29,"UnknownBool":true,"UnknownNull":null,"Labels":{"private":"not retained"},"Env":["PRIVATE=not retained"]}`
	rows, err := ParseResources(Containers, []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	want := []Resource{{Kind: Containers, Key: "abc123", ID: "abc123", Name: "demo-web", Target: "abc123", State: "running", Summary: "example.test/demo:latest · Up 2 minutes"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %+v, want %+v", rows, want)
	}
}

func TestResourceJSONRejectsWrongTypeKnownFields(t *testing.T) {
	for _, field := range []string{"ID", "Names", "Image", "State", "Status", "Repository", "Tag", "Size", "Name", "Driver", "Scope"} {
		for _, value := range []string{`{}`, `[]`, `29`, `true`, `null`} {
			t.Run(field+"/"+value, func(t *testing.T) {
				input := `{"ID":"abc123","Names":"demo-web","` + field + `":` + value + `}`
				if _, err := ParseResources(Containers, []byte(input)); err == nil {
					t.Fatal("accepted non-string known field")
				}
			})
		}
	}
}

func TestResourceJSONAndImageReferences(t *testing.T) {
	cases := []struct {
		s                   Section
		input               string
		name, target, state string
	}{
		{Containers, `{"ID":"abc123","Names":"demo-web","Image":"example.test/demo:latest","State":"running","Status":"Up 2 minutes","Labels":"secret=hidden"}`, "demo-web", "abc123", "running"},
		{Images, `{"ID":"sha256:abc123","Repository":"example.test/demo","Tag":"latest","Size":"12MB"}`, "example.test/demo:latest", "example.test/demo:latest", ""},
		{Images, `{"ID":"sha256:abc123","Repository":"<none>","Tag":"<none>","Size":"12MB"}`, "sha256:abc123", "sha256:abc123", ""},
		{Volumes, `{"Name":"demo-web","Driver":"local","Labels":"secret=hidden"}`, "demo-web", "demo-web", ""},
		{Networks, `{"ID":"def456","Name":"demo-web","Driver":"bridge","Scope":"local"}`, "demo-web", "def456", ""},
	}
	for _, tc := range cases {
		rows, err := ParseResources(tc.s, []byte(tc.input+"\n"))
		if err != nil || len(rows) != 1 {
			t.Fatalf("parse: %v %+v", err, rows)
		}
		r := rows[0]
		if r.Name != tc.name || r.Target != tc.target || r.State != tc.state || strings.Contains(r.Summary, "secret") {
			t.Fatalf("bad row: %+v", r)
		}
	}
	for _, data := range []string{"{broken", `{"ID":"abc"} {oops}`, `{"ID":45}`, strings.Repeat("x", OutputLimit+1)} {
		if _, err := ParseResources(Containers, []byte(data)); err == nil {
			t.Fatal("accepted malformed/large data")
		}
	}
	r := &recordingRunner{output: []byte(cases[0].input)}
	d := Docker{Exec: r, Endpoint: Endpoint{Host: "unix:///example.test"}}
	rows, err := d.List(context.Background(), Containers)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if !reflect.DeepEqual(r.calls[0], []string{"--host", "unix:///example.test", "container", "ls", "--all", "--no-trunc", "--format", "{{json .}}"}) {
		t.Fatal(r.calls)
	}
}
