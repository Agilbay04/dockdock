package docker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// sdkAdapter is deliberately separate from Docker until endpoint transport,
// including context-specific SSH and TLS, has been resolved by the caller.
type sdkAdapter struct {
	client    *client.Client
	transport *sdkTransport
	closeOnce sync.Once
	closeErr  error
}

type sdkBoundedTransport struct{ base http.RoundTripper }

const sdkErrorResponseBodyLimit = 1 << 20 // Moby's error decoder stops at 1 MiB.

type diskUsageCaptureKey struct{}
type diskUsageCapture struct{ body []byte }

func markOversizeSDKError(resp *http.Response) *http.Response {
	message := []byte(fmt.Sprintf("HTTP %d %s: response body exceeded the safety limit of %d bytes and was truncated", resp.StatusCode, http.StatusText(resp.StatusCode), sdkErrorResponseBodyLimit))
	if resp.Header == nil {
		resp.Header = make(http.Header)
	}
	resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
	resp.Header.Set("Content-Length", fmt.Sprint(len(message)))
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("Transfer-Encoding")
	resp.ContentLength = int64(len(message))
	resp.TransferEncoding = nil
	resp.Body = io.NopCloser(bytes.NewReader(message))
	return resp
}

func (t sdkBoundedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	// Streaming operations have their own bounded consumers; upgrades must
	// retain their original bidirectional body.
	path := req.URL.Path
	if resp.StatusCode == http.StatusSwitchingProtocols || (resp.StatusCode >= 200 && resp.StatusCode < 300 &&
		(strings.HasSuffix(path, "/logs") || (strings.HasSuffix(path, "/stats") && req.URL.Query().Get("stream") != "false" && req.URL.Query().Get("stream") != "0") ||
			strings.HasSuffix(path, "/images/create") || strings.HasSuffix(path, "/push"))) {
		return resp, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, OutputLimit+1))
	closeErr := resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= http.StatusBadRequest && len(b) >= sdkErrorResponseBodyLimit {
		return markOversizeSDKError(resp), nil
	}
	if len(b) > OutputLimit {
		return nil, ErrOutputLimit
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if capture, ok := req.Context().Value(diskUsageCaptureKey{}).(*diskUsageCapture); ok && strings.HasSuffix(path, "/system/df") && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		capture.body = b
	}
	resp.Body = io.NopCloser(bytes.NewReader(b))
	return resp, nil
}

func newSDKAdapter(host string, transport *http.Client) (*sdkAdapter, error) {
	var owner *sdkTransport
	if transport != nil {
		owner, _ = transport.Transport.(*sdkTransport)
	}
	if host == "" || transport == nil {
		if owner != nil {
			_ = owner.Close()
		}
		return nil, fmt.Errorf("SDK endpoint and HTTP client required")
	}
	bounded := *transport
	base := bounded.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	bounded.Transport = sdkBoundedTransport{base: base}
	c, err := client.New(client.WithHost(host), client.WithHTTPClient(&bounded))
	if err != nil {
		if owner != nil {
			_ = owner.Close()
		}
		return nil, err
	}
	return &sdkAdapter{client: c, transport: owner}, nil
}
func (s *sdkAdapter) Close() error {
	s.closeOnce.Do(func() {
		s.closeErr = s.client.Close()
		if s.transport != nil {
			if err := s.transport.Close(); s.closeErr == nil {
				s.closeErr = err
			}
		}
	})
	return s.closeErr
}

func (s *sdkAdapter) listContainers(ctx context.Context) ([]Resource, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.client.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}
	rows := make([]Resource, 0, len(result.Items))
	seen := make(map[string]bool)
	for _, item := range result.Items {
		name := ""
		if len(item.Names) > 0 {
			name = strings.TrimPrefix(item.Names[0], "/")
		}
		if item.ID == "" || name == "" {
			return nil, fmt.Errorf("Docker Containers row missing identity")
		}
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		rows = append(rows, Resource{Kind: Containers, Key: item.ID, ID: item.ID, Target: item.ID, Name: name, State: string(item.State), Summary: item.Image + " · " + item.Status, Health: "unknown", MetadataError: "Metadata pending"})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, nil
}
