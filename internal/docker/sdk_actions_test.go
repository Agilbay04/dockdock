package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKActionRequests(t *testing.T) {
	tests := []struct {
		name, method, path, query, body string
		call                            func(*sdkAdapter) error
	}{
		{"start", "POST", "/containers/abc/start", "", "", func(a *sdkAdapter) error { return a.containerAction(context.Background(), "start", "abc", "") }},
		{"stop", "POST", "/containers/abc/stop", "t=10", "", func(a *sdkAdapter) error { return a.containerAction(context.Background(), "stop", "abc", "") }},
		{"restart", "POST", "/containers/abc/restart", "t=10", "", func(a *sdkAdapter) error { return a.containerAction(context.Background(), "restart", "abc", "") }},
		{"pause", "POST", "/containers/abc/pause", "", "", func(a *sdkAdapter) error { return a.containerAction(context.Background(), "pause", "abc", "") }},
		{"unpause", "POST", "/containers/abc/unpause", "", "", func(a *sdkAdapter) error { return a.containerAction(context.Background(), "unpause", "abc", "") }},
		{"rename", "POST", "/containers/abc/rename", "name=new-name", "", func(a *sdkAdapter) error { return a.containerAction(context.Background(), "rename", "abc", "new-name") }},
		{"remove-container", "DELETE", "/containers/abc", "", "", func(a *sdkAdapter) error { return a.containerAction(context.Background(), "remove", "abc", "") }},
		{"create-volume", "POST", "/volumes/create", "", `{"Name":"data","Driver":"local"}`, func(a *sdkAdapter) error { _, err := a.createVolume(context.Background(), "data", "local"); return err }},
		{"remove-volume", "DELETE", "/volumes/data", "", "", func(a *sdkAdapter) error { return a.removeVolume(context.Background(), "data") }},
		{"create-network", "POST", "/networks/create", "", `{"Name":"net","Driver":"bridge"}`, func(a *sdkAdapter) error {
			_, err := a.createNetwork(context.Background(), "net", "bridge", true, false)
			return err
		}},
		{"remove-network", "DELETE", "/networks/net", "", "", func(a *sdkAdapter) error { return a.removeNetwork(context.Background(), "net") }},
		{"connect", "POST", "/networks/net/connect", "", `{"Container":"abc"}`, func(a *sdkAdapter) error { return a.connectNetwork(context.Background(), "net", "abc", false) }},
		{"disconnect", "POST", "/networks/net/disconnect", "", `{"Container":"abc","Force":false}`, func(a *sdkAdapter) error { return a.connectNetwork(context.Background(), "net", "abc", true) }},
		{"tag", "POST", "/images/abc/tag", "repo=docker.io%2Flibrary%2Fdemo&tag=v1", "", func(a *sdkAdapter) error { return a.tagImage(context.Background(), "abc", "demo:v1") }},
		{"remove-image", "DELETE", "/images/demo:v1", "noprune=1", "", func(a *sdkAdapter) error { return a.removeImage(context.Background(), "demo:v1") }},
		{"history", "GET", "/images/abc/history", "", "", func(a *sdkAdapter) error { _, err := a.imageHistory(context.Background(), "abc"); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", "1.45")
					return
				}
				if tt.name == "remove-network" && r.Method == http.MethodGet && r.URL.Path == "/v1.45/networks/net" {
					fmt.Fprint(w, `{"Id":"net","Name":"custom","Driver":"bridge"}`)
					return
				}
				called = true
				if r.Method != tt.method || r.URL.Path != "/v1.45"+tt.path || r.URL.RawQuery != tt.query {
					t.Errorf("unexpected %s %s", r.Method, r.URL.String())
				}
				if tt.body != "" {
					var want, got map[string]any
					if err := json.Unmarshal([]byte(tt.body), &want); err != nil {
						t.Fatal(err)
					}
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatal(err)
					}
					for k, v := range want {
						if got[k] != v {
							t.Errorf("%s got %v want %v", k, got[k], v)
						}
					}
					if tt.name == "create-network" && (got["Internal"] != true || got["Attachable"] != false) {
						t.Errorf("unsafe network flags: %v", got)
					}
				}
				switch tt.name {
				case "create-volume":
					fmt.Fprint(w, `{"Name":"data"}`)
				case "create-network":
					fmt.Fprint(w, `{"Id":"network-id"}`)
				case "remove-image", "history":
					fmt.Fprint(w, `[]`)
				default:
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer server.Close()
			a, err := newSDKAdapter(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			if err = tt.call(a); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("no request")
			}
		})
	}
}

func TestSDKRemoveNetworkRejectsBuiltinByID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		if r.Method != http.MethodGet {
			t.Errorf("unexpected mutation: %s %s", r.Method, r.URL)
			return
		}
		fmt.Fprint(w, `{"Id":"network-id","Name":"bridge","Driver":"bridge"}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.removeNetwork(context.Background(), "network-id"); err == nil {
		t.Fatal("built-in network accepted by ID")
	}
}

func TestSDKRemoveNetworkInspectSafety(t *testing.T) {
	cases := []struct {
		name, response string
		status         int
		remove         bool
	}{
		{"host-name", `{"Id":"full-id","Name":"host","Driver":"bridge"}`, 200, false},
		{"none-name", `{"Id":"full-id","Name":"none","Driver":"bridge"}`, 200, false},
		{"host-driver", `{"Id":"full-id","Name":"other","Driver":"host"}`, 200, false},
		{"null-driver", `{"Id":"full-id","Name":"other","Driver":"null"}`, 200, false},
		{"default-bridge", `{"Id":"full-id","Name":"other","Driver":"bridge","Options":{"com.docker.network.bridge.default_bridge":"true"}}`, 200, false},
		{"ingress", `{"Id":"full-id","Name":"other","Driver":"overlay","Ingress":true}`, 200, false},
		{"mismatched-id", `{"Id":"different-id","Name":"other","Driver":"bridge"}`, 200, false},
		{"missing-id", `{"Name":"other","Driver":"bridge"}`, 200, false},
		{"missing-name", `{"Id":"full-id","Driver":"bridge"}`, 200, false},
		{"missing-driver", `{"Id":"full-id","Name":"other"}`, 200, false},
		{"inspect-failed", `{"message":"not found"}`, 404, false},
		{"custom-bridge", `{"Id":"full-id","Name":"other","Driver":"bridge"}`, 200, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", "1.45")
					return
				}
				requests = append(requests, r.Method+" "+r.URL.String())
				if r.Method == http.MethodGet {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.response)
					return
				}
				// A daemon conflict must be propagated, not retried with force.
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"message":"network in use"}`)
			}))
			defer server.Close()
			a, err := newSDKAdapter(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			err = a.removeNetwork(context.Background(), "full-id")
			if err == nil {
				t.Fatal("expected refusal or daemon conflict")
			}
			want := []string{"GET /v1.45/networks/full-id"}
			if tc.remove {
				want = append(want, "DELETE /v1.45/networks/full-id")
				if !strings.Contains(err.Error(), "network in use") {
					t.Fatalf("lost conflict: %v", err)
				}
			}
			if fmt.Sprint(requests) != fmt.Sprint(want) {
				t.Fatalf("requests: got %v want %v", requests, want)
			}
		})
	}
}

func TestSDKCreateOptions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		var b map[string]any
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(r.URL.Path, "volumes") {
			if b["DriverOpts"].(map[string]any)["type"] != "tmpfs" {
				t.Errorf("volume options: %v", b)
			}
			fmt.Fprint(w, `{"Name":"data"}`)
			return
		}
		config := b["IPAM"].(map[string]any)["Config"].([]any)[0].(map[string]any)
		if config["Subnet"] != "10.23.0.0/24" || config["Gateway"] != "10.23.0.1" {
			t.Errorf("IPAM: %v", config)
		}
		fmt.Fprint(w, `{"Id":"id"}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err = a.createVolumeWithOptions(context.Background(), "data", "local", map[string]string{"type": "tmpfs"}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.createNetworkWithIPAM(context.Background(), "net", "bridge", false, false, "10.23.0.0/24", "10.23.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, err = a.createNetworkWithIPAM(context.Background(), "net", "bridge", false, false, "invalid", ""); err == nil {
		t.Fatal("invalid subnet accepted")
	}
}

func TestSDKActionErrors(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			return
		}
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(409)
		fmt.Fprint(w, `{"message":"conflict"}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err = a.containerAction(context.Background(), "remove", "abc", ""); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected daemon conflict, got %v", err)
	}
	if err = a.containerAction(context.Background(), "unknown", "abc", ""); err == nil {
		t.Fatal("unknown action accepted")
	}
	if err = a.removeNetwork(context.Background(), "bridge"); err == nil {
		t.Fatal("built-in network removal accepted")
	}
	if _, err = a.createVolume(context.Background(), "", ""); err == nil {
		t.Fatal("anonymous volume accepted")
	}
	if err = a.removeImage(context.Background(), "repo:tag?force=1"); err == nil {
		t.Fatal("unsafe image reference accepted")
	}
	if _, err = a.imageHistory(context.Background(), "repo:tag\n"); err == nil {
		t.Fatal("unsafe image history reference accepted")
	}
	if requests != 1 {
		t.Fatalf("invalid requests reached daemon: %d", requests)
	}
}
