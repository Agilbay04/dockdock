package docker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKDiskUsageMissingAggregateIsNotZero(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.52")
			fmt.Fprint(w, "OK")
			return
		}
		fmt.Fprint(w, `{"ImageUsage":{"TotalCount":0,"ActiveCount":0,"TotalSize":0,"Reclaimable":0}}`)
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, err := a.diskUsage(context.Background())
	if err == nil && strings.Contains(got, "Containers\n  Total: 0 · Active: 0") {
		t.Fatalf("missing container aggregate reported as zero: %s", got)
	}
}
