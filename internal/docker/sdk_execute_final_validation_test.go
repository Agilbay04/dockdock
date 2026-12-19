package docker

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSDKExecuteRejectsIdentityDriftAfterPreflight(t *testing.T) {
	testSDKExecuteFinalIdentityValidation(t, true)
}

func TestSDKExecuteAcceptsStableIdentityAtFinalDispatch(t *testing.T) {
	testSDKExecuteFinalIdentityValidation(t, false)
}

func testSDKExecuteFinalIdentityValidation(t *testing.T, drift bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("owned Unix socket fixture")
	}
	// Avoid embedding long test names in Unix socket paths.
	directory, err := os.MkdirTemp("", "sdk-final-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	socket := filepath.Join(directory, "engine.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	approvedID := "sha256:" + strings.Repeat("a", 64)
	liveID := approvedID
	var mu sync.Mutex
	inspections, mutations := 0, 0
	var requests []string
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.47")
			return
		}
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/images/example.test/fixture:v1/json") {
			inspections++
			// Prepare captures the first response; Execute preflight receives
			// the second approved snapshot. Change the live tag only AFTER
			// that snapshot is written, without sleeps or concurrent edits.
			_ = json.NewEncoder(w).Encode(map[string]string{"Id": liveID})
			if drift && inspections == 2 {
				liveID = "sha256:" + strings.Repeat("b", 64)
			}
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			mutations++
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/images/"+approvedID+"/tag") && r.URL.Query().Get("repo") == "example.test/fixture" && r.URL.Query().Get("tag") == "v2" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.Error(w, "unexpected fixture request", http.StatusBadRequest)
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	// Process selects the production Execute/binding path. A missing CLI
	// ensures this fixture cannot silently fall back to a Docker subprocess.
	d := Docker{Exec: Process{Path: filepath.Join(t.TempDir(), "missing-cli")}, Endpoint: Endpoint{Host: "unix://" + socket}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o, err := d.Prepare(ctx, Draft{
		Kind: "image.tag", Endpoint: d.Endpoint.Identity(),
		Resource: Resource{Kind: Images, Key: "fixture", ID: approvedID, Target: "example.test/fixture:v1", Name: "fixture"},
		Values:   map[string]string{"reference": "example.test/fixture:v2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Execute(ctx, o)
	mu.Lock()
	defer mu.Unlock()
	if drift {
		if err == nil || !strings.Contains(err.Error(), "image identity changed since confirmation") || mutations != 0 || inspections != 3 {
			t.Fatalf("identity drift must be rejected at final dispatch: err=%v inspections=%d mutations=%d requests=%v", err, inspections, mutations, requests)
		}
		return
	}
	if err != nil || mutations != 1 || inspections != 3 {
		t.Fatalf("stable approval must dispatch exactly once using its immutable image ID: err=%v inspections=%d mutations=%d requests=%v", err, inspections, mutations, requests)
	}
}
