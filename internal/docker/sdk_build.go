package docker

import (
	"context"
	"fmt"
	"net"
	"net/http"

	"github.com/moby/moby/client"
)

// newSDKBuildHijackClient constructs a client whose raw dialer re-verifies
// the pinned context. BuildKit's hijacks bypass the normal RoundTripper.
// Callers own client closure and every successfully opened stream.
func newSDKBuildHijackClient(t *sdkTransport) (*client.Client, error) {
	if t == nil || t.transport == nil || t.transport.DialContext == nil {
		return nil, fmt.Errorf("SDK build dialer unavailable")
	}
	transport := t.transport.Clone()
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if t.closed.Load() {
			return nil, fmt.Errorf("SDK transport closed")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := t.docker.verify(ctx); err != nil {
			return nil, err
		}
		if t.closed.Load() {
			return nil, fmt.Errorf("SDK transport closed")
		}
		return dial(ctx, network, address)
	}
	return client.New(client.WithHost(t.host), client.WithHTTPClient(&http.Client{Transport: transport}))
}

func newSDKBuildSessionDialer(t *sdkTransport) (func(context.Context, string, map[string][]string) (net.Conn, error), func() error, error) {
	c, err := newSDKBuildHijackClient(t)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, proto string, meta map[string][]string) (net.Conn, error) {
		if proto != "h2c" {
			return nil, fmt.Errorf("unsupported build session protocol")
		}
		return c.DialHijack(ctx, "http://docker/session", proto, meta)
	}, c.Close, nil
}

// The BuildKit control client supplies an address, but this adapter must never
// dial it: the selected Docker endpoint is already captured by the transport.
func newSDKBuildControlDialer(t *sdkTransport) (func(context.Context, string) (net.Conn, error), func() error, error) {
	c, err := newSDKBuildHijackClient(t)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, _ string) (net.Conn, error) {
		return c.DialHijack(ctx, "http://docker/grpc", "h2c", nil)
	}, c.Close, nil
}
