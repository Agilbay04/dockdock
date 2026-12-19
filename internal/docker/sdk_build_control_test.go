package docker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestSDKBuildControlHijackVerifiesContext(t *testing.T) {
	p := filepath.Join(t.TempDir(), "control.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var seen atomic.Int32
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		if r.URL.Path != "/grpc" || r.Header.Get("Upgrade") != "h2c" {
			t.Errorf("unexpected control upgrade %s %#v", r.URL, r.Header)
		}
		c, rw, e := w.(http.Hijacker).Hijack()
		if e != nil {
			t.Error(e)
			return
		}
		defer c.Close()
		fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: h2c\r\n\r\n")
		rw.Flush()
	})}
	defer s.Close()
	go s.Serve(l)
	exec := &transportExec{data: []byte("pinned")}
	tr, err := newSDKTransport(Docker{Exec: exec, Endpoint: Endpoint{Context: "fixture", address: "unix://" + p, fingerprint: sha256.Sum256(exec.data)}})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	dial, closeDial, err := newSDKBuildControlDialer(tr)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDial()
	c, err := dial(context.Background(), "ignored-untrusted-address")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	exec.data = []byte("changed")
	if c, err = dial(context.Background(), "ignored"); err == nil {
		c.Close()
		t.Fatal("changed context accepted")
	}
	if seen.Load() != 1 {
		t.Fatalf("got %d control requests", seen.Load())
	}
}
