package docker

import (
	"fmt"
	"sync"
)

// sdkSession is shared by value copies and bound to one immutable endpoint.
type sdkSession struct {
	mu       sync.Mutex
	endpoint Endpoint
	adapter  *sdkAdapter
	closed   bool
}

func (d Docker) sdkClient() (*sdkAdapter, func(), error) {
	if d.sdk == nil {
		t, err := newSDKTransport(d)
		if err != nil {
			return nil, nil, err
		}
		a, err := newSDKAdapter(t.host, t.httpClient)
		if err != nil {
			return nil, nil, err
		}
		return a, func() { _ = a.Close() }, nil
	}
	s := d.sdk
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, fmt.Errorf("SDK session closed")
	}
	if s.adapter != nil {
		if s.endpoint != d.Endpoint {
			return nil, nil, fmt.Errorf("SDK session endpoint changed")
		}
		return s.adapter, func() {}, nil
	}
	t, err := newSDKTransport(d)
	if err != nil {
		return nil, nil, err
	}
	a, err := newSDKAdapter(t.host, t.httpClient)
	if err != nil {
		return nil, nil, err
	}
	s.endpoint = d.Endpoint
	s.adapter = a
	return a, func() {}, nil
}

// Close terminates the endpoint session shared by all copies.
func (d Docker) Close() error {
	if d.sdk == nil {
		return nil
	}
	d.sdk.mu.Lock()
	defer d.sdk.mu.Unlock()
	if d.sdk.closed {
		return nil
	}
	d.sdk.closed = true
	if d.sdk.adapter != nil {
		return d.sdk.adapter.Close()
	}
	return nil
}
