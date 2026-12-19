package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
)

func TestSDKImageTransferLimitWithoutBoundedTransport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		fmt.Fprint(w, `{"status":"done"}`+strings.Repeat(" ", OutputLimit))
	}))
	defer server.Close()
	c, err := client.New(client.WithHost(server.URL), client.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	a := &sdkAdapter{client: c}
	if err := a.pullImage(context.Background(), "demo:v1", nil); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("expected output limit, got %v", err)
	}
}

func TestSDKImageTransferFailuresAndPush(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		push       bool
		wantLimit  bool
	}{
		{"push", `{"status":"pushed"}`, true, false},
		{"daemon error", `{"error":"synthetic-secret"}`, false, false},
		{"detail error", `{"errorDetail":{"message":"synthetic-secret"}}`, false, false},
		{"malformed", `{"status":`, false, false},
		{"empty", ``, false, false},
		{"limit", `{"status":"` + strings.Repeat("x", OutputLimit) + `"}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", "1.45")
					fmt.Fprint(w, "OK")
					return
				}
				if tc.push && (r.URL.Path != "/v1.45/images/example.test/demo/push" || r.URL.Query().Get("tag") != "v1") {
					t.Errorf("bad push request %s", r.URL.String())
				}
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			a, err := newSDKAdapter(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			if tc.push {
				err = a.pushImage(context.Background(), "example.test/demo:v1", nil)
			} else {
				err = a.pullImage(context.Background(), "example.test/demo:v1", nil)
			}
			if tc.push {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || strings.Contains(err.Error(), "synthetic-secret") {
				t.Fatalf("unexpected error %v", err)
			}
			if tc.wantLimit && !errors.Is(err, ErrOutputLimit) {
				t.Fatalf("expected limit, got %v", err)
			}
		})
	}
}

func TestSDKImageTransferCancellationAndResolverFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := a.pullImage(ctx, "demo:v1", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	err = a.pullImage(context.Background(), "demo:v1", func(context.Context, string) (registry.AuthConfig, error) {
		return registry.AuthConfig{}, errors.New("synthetic-secret")
	})
	if err == nil || strings.Contains(err.Error(), "synthetic-secret") {
		t.Fatalf("resolver leaked: %v", err)
	}
}

func TestSDKTransferWithInjectedConfigResolver(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"auths":{"example.test":{"auth":"dXNlcjpzeW50aGV0aWM="}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		requests++
		b, err := base64.URLEncoding.DecodeString(r.Header.Get("X-Registry-Auth"))
		var auth registry.AuthConfig
		if err != nil || json.Unmarshal(b, &auth) != nil || auth.Username != "user" || auth.Password != "synthetic" || auth.ServerAddress != "example.test" {
			t.Error("incorrect auth header")
		}
		fmt.Fprint(w, `{"status":"done"}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.pullImage(context.Background(), "example.test/demo:v1", resolveSDKRegistryAuth); err != nil {
		t.Fatal(err)
	}
	if err := a.pushImage(context.Background(), "example.test/demo:v1", resolveSDKRegistryAuth); err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatalf("got %d transfer requests", requests)
	}
}

func TestSDKImagePullUsesResolvedRegistryAuth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		if r.URL.Path != "/v1.45/images/create" || r.URL.Query().Get("fromImage") != "docker.io/library/demo" || r.URL.Query().Get("tag") != "v1" {
			t.Errorf("unexpected request %s", r.URL.String())
		}
		b, err := base64.URLEncoding.DecodeString(r.Header.Get("X-Registry-Auth"))
		if err != nil {
			t.Error(err)
			return
		}
		var a registry.AuthConfig
		if err := json.Unmarshal(b, &a); err != nil || a.Username != "user" || a.Password != "synthetic-secret" {
			t.Error("incorrect auth header")
		}
		fmt.Fprintln(w, `{"status":"done"}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	resolver := func(ctx context.Context, host string) (registry.AuthConfig, error) {
		if host != "docker.io" {
			t.Errorf("host %q", host)
		}
		return registry.AuthConfig{Username: "user", Password: "synthetic-secret"}, nil
	}
	if err := a.pullImage(context.Background(), "demo:v1", resolver); err != nil {
		t.Fatal(err)
	}
}
