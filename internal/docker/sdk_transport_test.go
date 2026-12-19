package docker

import (
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestSDKTransportUsesCapturedUnixSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ApiVersion":"1.44","MinAPIVersion":"1.24"}`))
	})}
	defer server.Close()
	go server.Serve(l)
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	factory, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix://" + path}})
	if err != nil {
		t.Fatal(err)
	}
	defer factory.Close()
	resp, err := factory.httpClient.Get("http://docker/version")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.Status)
	}
}
