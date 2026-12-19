package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSDKExecInteractiveProtocol(t *testing.T) {
	resized := make(chan string, 1)
	input := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_ping":
			w.Header().Set("API-Version", "1.45")
			fmt.Fprint(w, "OK")
		case strings.HasSuffix(r.URL.Path, "/containers/abc/exec"):
			var v map[string]any
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
				return
			}
			if v["Tty"] != true || v["AttachStdin"] != true {
				t.Errorf("exec options: %v", v)
			}
			fmt.Fprint(w, `{"Id":"exec1"}`)
		case strings.HasSuffix(r.URL.Path, "/exec/exec1/start"):
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				t.Error(err)
				return
			}
			c, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\nimmediate")
			rw.Flush()
			s, _ := bufio.NewReader(c).ReadString('\n')
			input <- s
			io.Copy(io.Discard, c)
		case strings.HasSuffix(r.URL.Path, "/exec/exec1/resize"):
			resized <- r.URL.RawQuery
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.Error(w, "unexpected", 404)
		}
	}))
	defer srv.Close()
	tr := &sdkTransport{host: srv.URL, transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}, conns: make(map[*sdkSSHConn]struct{})}
	tr.httpClient = &http.Client{Transport: tr}
	a, err := newSDKAdapter(tr.host, tr.httpClient)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session, err := a.startSDKExec(ctx, tr, "abc", []string{"sh"}, 24, 80)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	b := make([]byte, 9)
	if _, err = io.ReadFull(session, b); err != nil || string(b) != "immediate" {
		t.Fatalf("early output %q: %v", b, err)
	}
	if _, err = session.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-input:
		if got != "hello\n" {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("input blocked")
	}
	if err = session.Resize(context.Background(), 40, 100); err != nil {
		t.Fatal(err)
	}
	if got := <-resized; got != "h=40&w=100" {
		t.Fatal(got)
	}
	cancel()
	done := make(chan error, 1)
	go func() { _, e := session.Read(make([]byte, 1)); done <- e }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancel did not close stream")
	}
}
