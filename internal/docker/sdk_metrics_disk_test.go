package docker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKDiskUsageSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.52")
			fmt.Fprint(w, "OK")
			return
		}
		if r.URL.Path != "/v1.52/system/df" || r.Method != "GET" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"ImageUsage":{"TotalCount":4,"ActiveCount":2,"TotalSize":3400,"Reclaimable":1000},"ContainerUsage":{"TotalCount":2,"ActiveCount":1,"TotalSize":1200,"Reclaimable":600},"VolumeUsage":{"TotalCount":1,"ActiveCount":1,"TotalSize":2000,"Reclaimable":0},"BuildCacheUsage":{"TotalCount":3,"ActiveCount":0,"TotalSize":2000,"Reclaimable":2000},"secret":"hidden"}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, err := a.diskUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Images", "Containers", "Local Volumes", "Build Cache", "Total: 4 · Active: 2", "Refresh is read-only", "separate confirmed action"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "hidden") {
		t.Fatal(got)
	}
}
