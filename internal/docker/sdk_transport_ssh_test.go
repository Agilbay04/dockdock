package docker

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSDKTransportSSHFixture(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$SSH_FIXTURE_LOG\"\nexec \"$SSH_FIXTURE_BIN\" -test.run '^TestSDKSSHChild$'\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SSH_FIXTURE_LOG", log)
	t.Setenv("SSH_FIXTURE_BIN", exe)
	t.Setenv("SDK_SSH_CHILD", "1")
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "ssh://alice@example.test:2222"}})
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := newSDKAdapter(tr.host, tr.httpClient)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := adapter.listContainers(context.Background())
	if err != nil || len(rows) != 0 {
		t.Fatalf("SDK list: %v %v", rows, err)
	}
	defer adapter.Close()
	for i := 0; i < 2; i++ {
		resp, err := tr.httpClient.Get("http://docker/version")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://docker/wait", nil)
	_, err = tr.httpClient.Do(req)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellation: %v", err)
	}
	tr.Close()
	tr.mu.Lock()
	remaining := len(tr.conns)
	tr.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("SSH children still tracked after close: %d", remaining)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := "-o BatchMode=yes -o StrictHostKeyChecking=yes -T -p 2222 -- alice@example.test 'docker' 'system' 'dial-stdio'\n"
	if string(b) != want {
		t.Fatalf("SSH argv/reuse: got %q, want %q", b, want)
	}
}
func TestSDKSSHChild(t *testing.T) {
	if os.Getenv("SDK_SSH_CHILD") != "1" {
		return
	}
	// The fixture implements a persistent HTTP/1.1 peer on stdin/stdout.
	r := bufio.NewReader(os.Stdin)
	for {
		req, err := http.ReadRequest(r)
		if err != nil {
			os.Exit(0)
		}
		req.Body.Close()
		if req.URL.Path == "/wait" {
			io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		}
		if req.URL.Path == "/_ping" {
			if req.Method == "HEAD" {
				io.WriteString(os.Stdout, "HTTP/1.1 200 OK\r\nAPI-Version: 1.45\r\nContent-Length: 0\r\n\r\n")
			} else {
				io.WriteString(os.Stdout, "HTTP/1.1 200 OK\r\nAPI-Version: 1.45\r\nContent-Length: 2\r\n\r\nOK")
			}
			continue
		}
		if strings.HasSuffix(req.URL.Path, "/containers/json") {
			io.WriteString(os.Stdout, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n[]")
			continue
		}
		io.WriteString(os.Stdout, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
	}
}
