package docker

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

type runnerFunc func(context.Context, ...string) ([]byte, error)

func (f runnerFunc) Run(ctx context.Context, args ...string) ([]byte, error) { return f(ctx, args...) }

func TestMetadataBoundedBatchesAndFullIDCollision(t *testing.T) {
	const n = 130
	calls := 0
	rows := make([]Resource, n)
	for i := range rows {
		rows[i] = Resource{ID: fmt.Sprintf("container-%064x", i+1)}
	}
	d := Docker{Endpoint: Endpoint{Host: "unix:///example.test"}, Exec: runnerFunc(func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		start := 0
		for i, a := range args {
			if a == "--" {
				start = i + 1
				break
			}
		}
		if len(args[start:]) > 64 {
			t.Fatal("unbounded batch")
		}
		var b strings.Builder
		for _, id := range args[start:] {
			fmt.Fprintf(&b, `{"ID":%q,"Name":"/demo","ImageID":"sha256:%s","State":"exited","Health":"no-healthcheck","Ports":{},"Exposed":{}}`+"\n", id, strings.Repeat("a", 64))
		}
		return []byte(b.String()), nil
	})}
	meta, err := d.containerMetadata(context.Background(), rows)
	if err != nil || len(meta) != n || calls != 3 {
		t.Fatal(len(meta), calls, err)
	}
	a := "sha256:" + strings.Repeat("a", 64)
	sibling := a[:70] + "b"
	d.Exec = runnerFunc(func(_ context.Context, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "container ls") {
			return []byte(`{"ID":"container-a","Names":"demo","State":"created"}`), nil
		}
		return []byte(`{"ID":"container-a","Name":"/demo","ImageID":"` + a + `","State":"created","Health":"no-healthcheck","Ports":{},"Exposed":{}}`), nil
	})
	got := d.enrichImageUsage(context.Background(), []Resource{{ID: a}, {ID: sibling}, {ID: a[:19]}})
	if len(got[0].Usage.Containers) != 1 || UsageText(got[1]) != "Unused" || got[2].Usage.Known {
		t.Fatal("prefix matching", got)
	}
}
