package docker

import (
	"context"
	"crypto/sha256"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type transportExec struct{ data []byte }

func (e *transportExec) Run(context.Context, ...string) ([]byte, error) { return e.data, nil }

func TestSDKTransportRejectsChangedContextBeforeDial(t *testing.T) {
	ex := &transportExec{data: []byte("changed")}
	ep := Endpoint{Context: "fixture", address: "unix:///does/not/exist", fingerprint: sha256.Sum256([]byte("original"))}
	tr, err := newSDKTransport(Docker{Endpoint: ep, Exec: ex})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	_, err = tr.httpClient.Get("http://docker/version")
	if err == nil || !strings.Contains(err.Error(), "context definition changed") {
		t.Fatalf("unexpected error: %v", err)
	}
}
func TestSDKTransportRejectsUnsupportedAndClosed(t *testing.T) {
	for _, host := range []string{"ssh://example/path", "tcp://127.0.0.1:2375", "unix://other/path", "unix://relative", "fd://0"} {
		if _, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: host}}); err == nil {
			t.Errorf("accepted %q", host)
		}
	}
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix:///tmp/fixture.sock"}})
	if err != nil {
		t.Fatal(err)
	}
	tr.Close()
	_, err = tr.httpClient.Get("http://docker/version")
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("unexpected error: %v", err)
	}
}
func TestSDKTransportCancellationAndReuse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "socket")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var n atomic.Int32
	s := &http.Server{ConnState: func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			n.Add(1)
		}
	}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			<-r.Context().Done()
			return
		}
		w.Write([]byte("ok"))
	})}
	defer s.Close()
	go s.Serve(l)
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix://" + path}})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	for i := 0; i < 2; i++ {
		r, e := tr.httpClient.Get("http://docker/")
		if e != nil {
			t.Fatal(e)
		}
		var b [2]byte
		r.Body.Read(b[:])
		r.Body.Close()
	}
	if n.Load() != 1 {
		t.Fatalf("connections: %d", n.Load())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://docker/wait", nil)
	_, err = tr.httpClient.Do(req)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected error: %v", err)
	}
}
