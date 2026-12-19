package docker

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

type sdkTestRoundTrip func(*http.Request) (*http.Response, error)

func (f sdkTestRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSDKBoundedTransportMarksOversizeDaemonErrors(t *testing.T) {
	body := "daemon-error: " + strings.Repeat("x", OutputLimit+1)
	headers := make(http.Header)
	headers.Set("Content-Length", strconv.Itoa(len(body)))
	tr := sdkBoundedTransport{base: sdkTestRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Header: headers, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	req, _ := http.NewRequest("GET", "http://docker/v1.45/containers/json", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("daemon status lost: %d", resp.StatusCode)
	}
	if len(got) > OutputLimit || !strings.Contains(string(got), "HTTP 500") || !strings.Contains(string(got), "response body exceeded the safety limit") {
		t.Fatalf("oversize error response lacked an explicit bounded diagnostic: len=%d prefix=%q", len(got), got[:min(len(got), 128)])
	}
	if resp.ContentLength != int64(len(got)) || resp.Header.Get("Content-Length") != strconv.Itoa(len(got)) || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("truncated error response metadata is inconsistent: length=%d headers=%v", resp.ContentLength, resp.Header)
	}
}

func TestSDKTransportStreamingDoesNotBuffer(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	tr := sdkBoundedTransport{base: sdkTestRoundTrip(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: pr}, nil })}
	req, _ := http.NewRequest("POST", "http://docker/v1.45/images/create", nil)
	done := make(chan *http.Response, 1)
	go func() { r, _ := tr.RoundTrip(req); done <- r }()
	select {
	case r := <-done:
		r.Body.Close()
	case <-time.After(100 * time.Millisecond):
		pw.Close()
		<-done
		t.Fatal("stream was buffered before returning")
	}
}

func TestSDKAdapterClosesOwnedTransport(t *testing.T) {
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix:///tmp/fixture.sock"}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := newSDKAdapter(tr.host, tr.httpClient)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	if !tr.closed.Load() {
		t.Fatal("adapter did not close transport")
	}
}

func TestSDKAdapterConstructorFailureClosesOwnedTransport(t *testing.T) {
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix:///tmp/fixture.sock"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newSDKAdapter("", tr.httpClient); err == nil {
		t.Fatal("expected invalid host error")
	}
	if !tr.closed.Load() {
		t.Fatal("constructor failure leaked transport")
	}
}

func TestSDKTransportNoGlobalTimeout(t *testing.T) {
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix:///tmp/fixture.sock"}})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	if tr.httpClient.Timeout != 0 {
		t.Fatalf("global timeout %v", tr.httpClient.Timeout)
	}
}

func TestSDKBoundedTransportPreservesUpgrade(t *testing.T) {
	rw := &sdkTestDuplex{Reader: strings.NewReader("hello")}
	tr := sdkBoundedTransport{base: sdkTestRoundTrip(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 101, Body: rw}, nil })}
	req, _ := http.NewRequestWithContext(context.Background(), "POST", "http://docker/v1.45/exec/id/start", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Body != rw {
		t.Fatal("upgrade connection replaced or closed")
	}
	if _, ok := resp.Body.(io.ReadWriteCloser); !ok {
		t.Fatal("upgrade lost write capability")
	}
}

type sdkTestDuplex struct{ io.Reader }

func (*sdkTestDuplex) Write(p []byte) (int, error) { return len(p), nil }
func (*sdkTestDuplex) Close() error                { return nil }
