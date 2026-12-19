package docker

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestSDKTransportAdapterIntegration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "socket")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[]`))
	})}
	defer s.Close()
	go s.Serve(l)
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix://" + p}})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	adapter, err := newSDKAdapter(tr.host, tr.httpClient)
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()
	_, err = adapter.listContainers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}
