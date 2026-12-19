package docker

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSDKLogsTTYAndMultiplex(t *testing.T) {
	for _, tty := range []bool{false, true} {
		t.Run(fmt.Sprint(tty), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/_ping":
					w.Header().Set("API-Version", "1.45")
					fmt.Fprint(w, "OK")
				case "/v1.45/containers/id/json":
					fmt.Fprintf(w, `{"Config":{"Tty":%v}}`, tty)
				case "/v1.45/containers/id/logs":
					q := r.URL.Query()
					if q.Get("tail") != "200" || q.Get("stdout") != "1" || q.Get("stderr") != "1" || q.Get("timestamps") != "1" {
						t.Errorf("query: %v", q)
					}
					if tty {
						fmt.Fprint(w, "hello\nworld\n")
						return
					}
					for i, s := range []string{"hello\n", "world\n"} {
						var h [8]byte
						h[0] = byte(i + 1)
						binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
						w.Write(h[:])
						fmt.Fprint(w, s)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			a, err := newSDKAdapter(server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			got, err := a.logs(context.Background(), Resource{Kind: Containers, Target: "id"})
			if err != nil || got != "hello\nworld" {
				t.Fatalf("%q %v", got, err)
			}
		})
	}
}

func TestSDKLogsCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
			return
		}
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
	_, err = a.logs(ctx, Resource{Kind: Containers, Target: "id"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestSDKLogsBoundAndKind(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_ping":
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
		case strings.HasSuffix(r.URL.Path, "/json"):
			fmt.Fprint(w, `{"Config":{"Tty":true}}`)
		default:
			fmt.Fprint(w, strings.Repeat("x", LogLimit+1))
		}
	}))
	defer server.Close()
	a, err := newSDKAdapter(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err = a.logs(context.Background(), Resource{Kind: Containers, Target: "id"}); err != ErrOutputLimit {
		t.Fatalf("got %v", err)
	}
	if _, err = a.logs(context.Background(), Resource{Kind: Images, Target: "id"}); err == nil {
		t.Fatal("expected error")
	}
}
