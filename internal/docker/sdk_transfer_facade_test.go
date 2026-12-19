package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSDKTransferFacadePullHelperAndPushHistory(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"credHelpers":{"example.test":"fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "docker-credential-fixture"), []byte("#!/bin/sh\nprintf '{\"Username\":\"fixture\",\"Secret\":\"synthetic-secret\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan string, 8)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.47")
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/json"):
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"Id":"sha256:abc"}`))
		case strings.HasSuffix(r.URL.Path, "/images/create"), strings.HasSuffix(r.URL.Path, "/push"):
			raw, e := base64.URLEncoding.DecodeString(r.Header.Get("X-Registry-Auth"))
			var a struct{ Username, Password string }
			if e != nil || json.Unmarshal(raw, &a) != nil || a.Username != "fixture" || a.Password != "synthetic-secret" {
				t.Error("incorrect registry auth")
			}
			seen <- r.URL.Path
			w.Write([]byte(`{"status":"done"}`))
		case strings.HasSuffix(r.URL.Path, "/history"):
			seen <- r.URL.Path
			w.Write([]byte(`[{"Id":"layer","Created":123,"Size":42,"CreatedBy":"private command"}]`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(500)
		}
	})}
	go srv.Serve(l)
	defer srv.Close()
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "missing")}, Endpoint: Endpoint{Host: "unix://" + socket}}
	r := Resource{Kind: Images, ID: "sha256:abc", Key: "key", Target: "example.test/demo:v1", Name: "demo"}
	for _, kind := range []string{"image.pull", "image.push", "image.history"} {
		draft := Draft{Kind: kind, Endpoint: d.Endpoint.Identity(), Resource: r, Values: map[string]string{"reference": "example.test/demo:v1"}}
		o, e := d.Prepare(context.Background(), draft)
		if e != nil {
			t.Fatalf("%s prepare: %v", kind, e)
		}
		out, e := d.Execute(context.Background(), o)
		if e != nil {
			t.Fatalf("%s execute: %v", kind, e)
		}
		if strings.Contains(out, "synthetic-secret") || strings.Contains(out, "private command") {
			t.Fatal("secret leaked")
		}
		if kind == "image.history" && !strings.Contains(out, "layer") {
			t.Fatalf("missing history: %q", out)
		}
		path := <-seen
		switch kind {
		case "image.pull":
			if !strings.HasSuffix(path, "/images/create") {
				t.Fatalf("pull path: %s", path)
			}
		case "image.push":
			if !strings.Contains(path, "/example.test/demo/push") {
				t.Fatalf("push path: %s", path)
			}
		case "image.history":
			if !strings.HasSuffix(path, "/images/sha256:abc/history") {
				t.Fatalf("history path: %s", path)
			}
		}
	}
}
