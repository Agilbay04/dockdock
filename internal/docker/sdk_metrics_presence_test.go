package docker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSDKDiskUsagePresenceVersions(t *testing.T) {
	for _, tc := range []struct{ version, body, want string }{
		{"1.52", `{"ImageUsage":{"TotalCount":2,"ActiveCount":1,"TotalSize":100,"Reclaimable":20},"ContainerUsage":{"TotalCount":0}}`, "Images\n  Total: 2 · Active: 1"},
		{"1.45", `{"Images":[],"LayersSize":0,"Containers":[],"Volumes":[],"BuildCache":[]}`, "Containers\n  Total: 0 · Active: 0"},
		{"1.45", `{"Images":[],"LayersSize":0}`, "Containers\n  Unknown"},
	} {
		t.Run(tc.version+tc.want, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", tc.version)
					fmt.Fprint(w, "OK")
					return
				}
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			a, err := newSDKAdapter(srv.URL, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			got, err := a.diskUsage(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("missing %q in %s", tc.want, got)
			}
			if tc.version == "1.52" && !strings.Contains(got, "Containers\n  Unknown") {
				t.Fatal(got)
			}
		})
	}
}

func TestSDKDiskUsagePluralAggregatesAPIV152(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.52")
			fmt.Fprint(w, "OK")
			return
		}
		fmt.Fprint(w, `{"ImagesUsage":{"TotalCount":2,"ActiveCount":1,"TotalSize":1000,"Reclaimable":250},"ContainersUsage":{"TotalCount":4,"ActiveCount":2,"TotalSize":2000,"Reclaimable":500},"VolumesUsage":{"TotalCount":3,"ActiveCount":1,"TotalSize":3000,"Reclaimable":750},"BuildCacheUsage":{"TotalCount":5,"ActiveCount":2,"TotalSize":4000,"Reclaimable":1000}}`)
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, err := a.diskUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Images\n  Total: 2 · Active: 1", "Containers\n  Total: 4 · Active: 2", "Local Volumes\n  Total: 3 · Active: 1", "Build Cache\n  Total: 5 · Active: 2", "Reclaimable: 1kB (25%)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func TestSDKDiskUsageConcurrentCaptureIsolation(t *testing.T) {
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.52")
			fmt.Fprint(w, "OK")
			return
		}
		mu.Lock()
		n++
		i := n
		mu.Unlock()
		if i%2 == 0 {
			fmt.Fprint(w, `{"ImageUsage":{"TotalCount":1,"ActiveCount":1,"TotalSize":1,"Reclaimable":0}}`)
		} else {
			fmt.Fprint(w, `{"ContainerUsage":{"TotalCount":1,"ActiveCount":1,"TotalSize":1,"Reclaimable":0}}`)
		}
	}))
	defer srv.Close()
	a, err := newSDKAdapter(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := a.diskUsage(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			images := strings.Contains(got, "Images\n  Total: 1")
			containers := strings.Contains(got, "Containers\n  Total: 1")
			if images == containers {
				t.Errorf("cross-request capture: %s", got)
			}
		}()
	}
	wg.Wait()
}
