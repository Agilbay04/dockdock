package docker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestSDKBuildSessionHijackVerifiesEveryStream(t *testing.T) {
	p := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var requests atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "POST" || r.URL.Path != "/session" || r.Header.Get("Upgrade") != "h2c" || r.Header.Get("X-Docker-Expose-Session-Uuid") != "test-session" {
			t.Errorf("bad session request: %s %s %#v", r.Method, r.URL, r.Header)
		}
		c, rw, e := w.(http.Hijacker).Hijack()
		if e != nil {
			t.Error(e)
			return
		}
		defer c.Close()
		fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: h2c\r\n\r\nearly")
		rw.Flush()
		b := make([]byte, 4)
		if _, e = io.ReadFull(c, b); e != nil || string(b) != "ping" {
			t.Errorf("stream: %q %v", b, e)
		}
	})}
	defer server.Close()
	go server.Serve(l)
	exec := &transportExec{data: []byte("original")}
	tr, err := newSDKTransport(Docker{Exec: exec, Endpoint: Endpoint{Context: "fixture", address: "unix://" + p, fingerprint: sha256.Sum256(exec.data)}})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	dial, closeDial, err := newSDKBuildSessionDialer(tr)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDial()
	c, err := dial(context.Background(), "h2c", map[string][]string{"X-Docker-Expose-Session-Uuid": {"test-session"}})
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 5)
	if _, err = io.ReadFull(c, b); err != nil || string(b) != "early" {
		t.Fatalf("early bytes %q: %v", b, err)
	}
	if _, err = c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	c.Close()
	exec.data = []byte("changed")
	if c, err = dial(context.Background(), "h2c", nil); err == nil {
		c.Close()
		t.Fatal("changed pinned context accepted")
	}
	if requests.Load() != 1 {
		t.Fatalf("got %d session requests", requests.Load())
	}
}
