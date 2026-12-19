package docker

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestSDKImageRemovalRevalidatesAndRemovesExactTag(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	id := "sha256:other"
	var calls []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.47")
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"Id":"` + id + `"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})}
	go srv.Serve(l)
	defer srv.Close()
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "missing")}, Endpoint: Endpoint{Host: "unix://" + socket}}
	r := Resource{Kind: Images, ID: "sha256:approved", Target: "example.test/demo:v1", Name: "demo"}
	a, err := NewAction("remove", r, d.Endpoint.Identity())
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Mutate(context.Background(), a); err == nil || len(calls) != 1 {
		t.Fatalf("changed tag: calls=%v err=%v", calls, err)
	}
	calls = nil
	id = r.ID
	if err = d.Mutate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || !strings.Contains(calls[0], "GET ") || !strings.HasSuffix(calls[1], "/images/"+r.Target) || !strings.HasPrefix(calls[1], "DELETE ") {
		t.Fatalf("unexpected calls: %v", calls)
	}
}

func TestSDKMutationFacadeStartAndApprovedVolume(t *testing.T) {
	p := filepath.Join(t.TempDir(), "e.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	paths := make(chan string, 4)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("Api-Version", "1.47")
			w.WriteHeader(200)
			return
		}
		paths <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/volumes/create") {
			_, _ = w.Write([]byte(`{"Name":"data"}`))
		} else {
			w.WriteHeader(204)
		}
	})}
	go srv.Serve(l)
	defer srv.Close()
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "missing")}, Endpoint: Endpoint{Host: "unix://" + p}}
	r := Resource{Kind: Containers, ID: "abc", Target: "abc", Name: "box"}
	a, err := NewAction("start", r, d.Endpoint.Identity())
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Mutate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	draft := Draft{Kind: "volume.create", Endpoint: d.Endpoint.Identity(), Values: map[string]string{"name": "data"}}
	o, err := d.Prepare(context.Background(), draft)
	if err != nil {
		t.Fatal(err)
	}
	tampered := o
	tampered.Draft = CloneDraft(o.Draft)
	tampered.Draft.Values["name"] = "unapproved"
	if _, err = d.Execute(context.Background(), tampered); err == nil {
		t.Fatal("tampered approval accepted")
	}
	if _, err = d.Execute(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if got := <-paths; !strings.Contains(got, "/containers/abc/start") {
		t.Fatal(got)
	}
	if got := <-paths; !strings.Contains(got, "/volumes/create") {
		t.Fatal(got)
	}
}
