package docker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSDKContainerListOversizeDaemonErrorPreservesStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, "daemon-error: "+strings.Repeat("x", OutputLimit+1))
	}))
	defer server.Close()
	adapter, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()
	_, err = adapter.listContainers(context.Background())
	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "response body exceeded the safety limit") {
		t.Fatalf("oversize daemon error status/truncation was not explicit: %v", err)
	}
}

func TestSDKContainerListErrorBodyAtSDKLimitIsExplicit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, strings.Repeat("x", 1<<20))
	}))
	defer server.Close()
	adapter, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()
	_, err = adapter.listContainers(context.Background())
	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "response body exceeded the safety limit") {
		t.Fatalf("SDK-size error body was not marked explicitly: %v", err)
	}
}

func TestSDKContainerListLimitsOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
		fmt.Fprint(w, `[{"Id":"`+strings.Repeat("x", OutputLimit)+`"}]`)
	}))
	defer server.Close()
	adapter, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()
	_, err = adapter.listContainers(context.Background())
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("got %v, want output limit error", err)
	}
}

func TestSDKContainerListNegotiatesAndMaps(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
		case "/v1.45/containers/json":
			if r.URL.Query().Get("all") != "1" {
				t.Errorf("all query: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `[{"Id":"abcdef","Names":["/demo"],"Image":"example:latest","State":"running","Status":"Up 2 minutes","Labels":{"secret":"hidden"}}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()
	rows, err := adapter.listContainers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Resource{{Kind: Containers, Key: "abcdef", ID: "abcdef", Name: "demo", Target: "abcdef", State: "running", Summary: "example:latest · Up 2 minutes", Health: "unknown", MetadataError: "Metadata pending"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %#v; want %#v", rows, want)
	}
}
