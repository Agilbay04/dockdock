package docker

import (
	"testing"
)

func TestSDKNamedPipeRejectsNonlocalAndAmbiguousEndpoints(t *testing.T) {
	for _, endpoint := range []string{"npipe://remote/pipe/docker_engine", "npipe:////remote/pipe/docker_engine", "npipe:////./pipe/../secret", "npipe:////./pipe/foo%2fbar", "npipe:////./pipe/foo?x=1", "npipe:////./pipe/foo/bar"} {
		t.Run(endpoint, func(t *testing.T) {
			tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: endpoint}})
			if err == nil {
				tr.Close()
				t.Fatalf("accepted unsafe endpoint %q", endpoint)
			}
		})
	}
}

func TestSDKNamedPipeConstructorPinsLogicalHost(t *testing.T) {
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "npipe:////./pipe/docker_engine"}})
	if err != nil {
		t.Fatalf("valid local named pipe rejected: %v", err)
	}
	defer tr.Close()
	if tr.host != "http://docker" {
		t.Fatalf("unexpected logical host %q", tr.host)
	}
}
