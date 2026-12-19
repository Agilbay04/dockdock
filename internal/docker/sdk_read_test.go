package docker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSDKReadDetailWhitelist(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
		case "/v1.45/containers/id/json":
			fmt.Fprint(w, `{"Id":"id","Name":"/demo","Created":"now","Config":{"Image":"demo:latest","Env":["PASSWORD=secret"]},"State":{"Status":"running","ExitCode":0}}`)
		case "/v1.45/images/id/json":
			fmt.Fprint(w, `{"Id":"id","RepoTags":["demo:latest"],"Created":"now","Architecture":"amd64","Os":"linux","Size":42,"Config":{"Env":["PASSWORD=secret"]}}`)
		case "/v1.45/volumes/id":
			fmt.Fprint(w, `{"Name":"id","Driver":"local","Scope":"local","Mountpoint":"/data","Labels":{"secret":"secret"}}`)
		case "/v1.45/networks/id":
			fmt.Fprint(w, `{"Id":"id","Name":"demo\u001b[31m","Driver":"bridge","Scope":"local","Internal":false,"Attachable":true,"Labels":{"secret":"secret"}}`)
		default:
			t.Errorf("unexpected %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, kind := range []Section{Containers, Images, Volumes, Networks} {
		got, err := a.detail(context.Background(), Resource{Kind: kind, Target: "id"})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if !strings.Contains(got, "ID: id") && kind != Volumes {
			t.Errorf("%s: %s", kind, got)
		}
		if strings.Contains(got, "secret") || strings.Contains(got, "\x1b") {
			t.Errorf("unsafe %s: %q", kind, got)
		}
	}
}

func TestSDKReadListsRejectInvalidAndOversized(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		tooLarge   bool
	}{
		{"identity", `[{"Id":"","RepoTags":["x:y"]}]`, false},
		{"size", `[{"Id":"` + strings.Repeat("x", OutputLimit) + `"}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Header().Set("API-Version", "1.45")
					fmt.Fprint(w, "OK")
					return
				}
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			a, err := newSDKAdapter(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			_, err = a.listImages(context.Background())
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.tooLarge && !errors.Is(err, ErrOutputLimit) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestSDKReadLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
		case "/v1.45/images/json":
			fmt.Fprint(w, `[{"Id":"sha256:abc","RepoTags":["sample:one","sample:two"],"Size":1234},{"Id":"sha256:def","RepoTags":null,"Size":0}]`)
		case "/v1.45/volumes":
			fmt.Fprint(w, `{"Volumes":[{"Name":"data","Driver":"local","Labels":{"secret":"hidden"}}],"Warnings":null}`)
		case "/v1.45/networks":
			fmt.Fprint(w, `[{"Id":"netid","Name":"private","Driver":"bridge","Scope":"local"}]`)
		default:
			t.Errorf("unexpected %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	images, err := a.listImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 3 || images[0].Name != "sample:one" || images[0].Key != "sha256:abc|sample:one" || images[0].Health != "unknown" || images[0].MetadataError != "Metadata pending" || images[2].Name != "sha256:def" {
		t.Fatalf("images: %#v", images)
	}
	volumes, err := a.listVolumes(context.Background())
	if err != nil || len(volumes) != 1 || volumes[0].Key != "data" || volumes[0].Summary != "local" {
		t.Fatalf("volumes: %#v %v", volumes, err)
	}
	networks, err := a.listNetworks(context.Background())
	if err != nil || len(networks) != 1 || networks[0].Target != "netid" || networks[0].Summary != "bridge · local" {
		t.Fatalf("networks: %#v %v", networks, err)
	}
}
