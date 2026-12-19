package docker

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bkclient "github.com/moby/buildkit/client"
	"github.com/opencontainers/go-digest"
)

func TestSDKBuildSolveCancelsStalledEngine(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	hit := make(chan struct{}, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case hit <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	})}
	defer server.Close()
	go server.Serve(l)
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix://" + sock}})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = sdkBuildSolve(ctx, tr, root, "", "example:test", nil)
	if time.Since(start) > 2*time.Second {
		t.Fatalf("cancellation took %s", time.Since(start))
	}
	if ctx.Err() == nil || err == nil {
		t.Fatalf("expected cancellation, got %v", err)
	}
	select {
	case <-hit:
	default:
		t.Fatal("engine not contacted")
	}
}

func TestSDKBuildStatusCollectionSanitizesAndBounds(t *testing.T) {
	ch := make(chan *bkclient.SolveStatus, 4)
	now := time.Now()
	d1 := digest.FromString("step1")
	ch <- &bkclient.SolveStatus{
		Vertexes: []*bkclient.Vertex{{Digest: d1, Name: "[1/2] FROM \x1b[31malpine\x1b[0m", Started: &now}},
		Logs:     []*bkclient.VertexLog{{Vertex: d1, Data: []byte("hello \x1b[2Jworld\n")}},
	}
	ch <- &bkclient.SolveStatus{
		Vertexes: []*bkclient.Vertex{{Digest: d1, Name: "[1/2] FROM \x1b[31malpine\x1b[0m", Completed: &now}},
		Logs:     []*bkclient.VertexLog{{Vertex: d1, Data: []byte(strings.Repeat("x", OutputLimit+100))}},
	}
	close(ch)
	var out strings.Builder
	collectSDKBuildStatus(ch, &out)
	got := out.String()
	if strings.Contains(got, "\x1b") {
		t.Fatalf("terminal escape leaked: %q", got)
	}
	if !strings.Contains(got, "[1/2] FROM alpine") || !strings.Contains(got, "hello world") {
		t.Fatalf("missing vertex or log output: %q", got)
	}
	if len(got) > OutputLimit {
		t.Fatalf("output exceeded OutputLimit: %d > %d", len(got), OutputLimit)
	}
}

func TestSDKDispatchImageBuildInvalidatesOnFailure(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := http.NewServeMux()
	_ = srv
	sock := filepath.Join(t.TempDir(), "engine.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})}
	defer server.Close()
	go server.Serve(l)
	tr, err := newSDKTransport(Docker{Endpoint: Endpoint{Host: "unix://" + sock}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := newSDKAdapter(tr.host, tr.httpClient)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	o := Operation{Draft: Draft{Kind: "image.build", Values: map[string]string{"directory": root, "tag": "example:test"}}}
	o.seal = operationSeal(o)
	invalidated := false
	d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() { invalidated = true }}
	_, handled, err := d.execute(context.Background(), o)
	if !handled || err == nil || !invalidated {
		t.Fatalf("handled=%v err=%v invalidated=%v", handled, err, invalidated)
	}
}
