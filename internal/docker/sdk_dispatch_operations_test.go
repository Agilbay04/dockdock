package docker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKDispatchOperations(t *testing.T) {
	cases := []struct {
		kind, method, path string
		values             map[string]string
		resource           Resource
		guards             []identityGuard
	}{
		{"container.unpause", "POST", "/containers/id/unpause", nil, Resource{ID: "id"}, nil},
		{"container.rename", "POST", "/containers/id/rename", map[string]string{"name": "renamed"}, Resource{ID: "id"}, nil},
		{"volume.create", "POST", "/volumes/create", map[string]string{"name": "data"}, Resource{}, nil},
		{"network.create", "POST", "/networks/create", map[string]string{"name": "net"}, Resource{}, nil},
		{"network.connect", "POST", "/networks/net/connect", nil, Resource{ID: "net"}, []identityGuard{{Kind: "container", ID: "id"}}},
		{"network.disconnect", "POST", "/networks/net/disconnect", nil, Resource{ID: "net"}, []identityGuard{{Kind: "container", ID: "id"}}},
		{"image.tag", "POST", "/images/sha256:approved/tag", map[string]string{"reference": "demo:v2"}, Resource{ID: "sha256:approved", Target: "demo:v1"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			called := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", "1.45")
					return
				}
				called = true
				if r.Method != tc.method || !strings.HasSuffix(r.URL.Path, tc.path) {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
				if tc.kind == "volume.create" {
					w.Write([]byte(`{"Name":"data"}`))
					return
				}
				if tc.kind == "network.create" {
					w.Write([]byte(`{"Id":"net"}`))
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()
			a, err := newSDKAdapter(srv.URL, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			o := Operation{Draft: Draft{Kind: tc.kind, Values: tc.values, Resource: tc.resource}, Guards: tc.guards}
			o.seal = operationSeal(o)
			invalidated := false
			d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() { invalidated = true }}
			_, handled, err := d.execute(context.Background(), o)
			if !handled || err != nil || !called || !invalidated {
				t.Fatalf("handled=%v err=%v called=%v invalidated=%v", handled, err, called, invalidated)
			}
		})
	}
}

func TestSDKDispatchContainerCreateAndRun(t *testing.T) {
	for _, kind := range []string{"container.create", "container.run"} {
		t.Run(kind, func(t *testing.T) {
			var created, started bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", "1.45")
					return
				}
				if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/containers/create") {
					created = true
					var payload struct {
						Image      string   `json:"Image"`
						Env        []string `json:"Env"`
						Cmd        []string `json:"Cmd"`
						HostConfig struct {
							Mounts []struct {
								Type   string `json:"Type"`
								Source string `json:"Source"`
								Target string `json:"Target"`
							} `json:"Mounts"`
						} `json:"HostConfig"`
					}
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						t.Fatal(err)
					}
					if payload.Image != "sha256:approved" {
						t.Fatalf("expected approved image guard ID, got %q", payload.Image)
					}
					if len(payload.Env) != 1 || payload.Env[0] != "A=1" || len(payload.Cmd) != 1 || payload.Cmd[0] != "sh" {
						t.Fatalf("unexpected env/cmd: %+v", payload)
					}
					if len(payload.HostConfig.Mounts) != 1 || payload.HostConfig.Mounts[0].Target != "/data" {
						t.Fatalf("unexpected mounts: %+v", payload.HostConfig.Mounts)
					}
					w.WriteHeader(http.StatusCreated)
					w.Write([]byte(`{"Id":"ctr-123"}`))
					return
				}
				if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/containers/ctr-123/start") {
					started = true
					w.WriteHeader(http.StatusNoContent)
					return
				}
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}))
			defer srv.Close()
			a, err := newSDKAdapter(srv.URL, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			o := Operation{
				Draft: Draft{
					Kind: kind,
					Values: map[string]string{
						"image":  "alpine:latest",
						"name":   "demo",
						"argv":   `["sh"]`,
						"ports":  `["127.0.0.1:8080:80/tcp"]`,
						"env":    `["A=1"]`,
						"mounts": `["type=bind,source=/host,target=/data,readonly"]`,
					},
				},
				Guards: []identityGuard{{Kind: "image", ID: "sha256:approved"}},
			}
			o.seal = operationSeal(o)
			invalidated := false
			d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() { invalidated = true }}
			out, handled, err := d.execute(context.Background(), o)
			if !handled || err != nil || out != "ctr-123" || !created || !invalidated {
				t.Fatalf("out=%q handled=%v err=%v created=%v invalidated=%v", out, handled, err, created, invalidated)
			}
			if wantStart := kind == "container.run"; started != wantStart {
				t.Fatalf("started=%v want=%v", started, wantStart)
			}
		})
	}
}
