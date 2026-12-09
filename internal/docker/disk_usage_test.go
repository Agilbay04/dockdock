package docker

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type diskDeadlineRunner struct {
	deadline time.Time
	ctx      context.Context
}

func (r *diskDeadlineRunner) Run(ctx context.Context, _ ...string) ([]byte, error) {
	r.deadline, _ = ctx.Deadline()
	r.ctx = ctx
	return nil, ctx.Err()
}

func TestDiskUsageSafetyInheritedBoundaries(t *testing.T) {
	r := &recordingRunner{output: []byte(" \n")}
	d := Docker{Exec: r, Endpoint: Endpoint{Host: "unix:///example.test"}}
	out, err := d.Detail(context.Background(), Resource{Kind: Section(-1)})
	if err != nil || !strings.Contains(out, "No Docker disk usage data") {
		t.Fatal("empty result", out, err)
	}
	r.output = []byte(strings.Repeat("x", OutputLimit+1))
	if _, err = d.Detail(context.Background(), Resource{Kind: Section(-1)}); !errors.Is(err, ErrOutputLimit) {
		t.Fatal("output not bounded", err)
	}
	data, _ := json.Marshal(map[string]any{"Type": "Images\u001b[31m\u202e", "TotalCount": "1", "Active": "0", "Size": "2MB", "Reclaimable": "2MB", "UnknownArray": []any{true, nil, 3}, "UnknownNumber": 2, "UnknownBoolean": true, "UnknownNull": nil})
	r.output = data
	out, err = d.Detail(context.Background(), Resource{Kind: Section(-1)})
	if err != nil || strings.ContainsAny(out, "\u001b\u202e") || strings.Contains(out, "Unknown") {
		t.Fatal("unsafe/unknown metadata", out, err)
	}
	endpoint, err := ResolveEndpoint(context.Background(), r, "chosen", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.calls = nil
	d.Endpoint = endpoint
	if _, err = d.Detail(context.Background(), Resource{Kind: Section(-1)}); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 2 || !reflect.DeepEqual(r.calls[0], []string{"context", "inspect", "chosen"}) || !reflect.DeepEqual(r.calls[1], []string{"--context", "chosen", "system", "df", "--format", "{{json .}}"}) {
		t.Fatal("not pinned", r.calls)
	}
	d.Endpoint.fingerprint = [32]byte{}
	r.calls = nil
	if _, err = d.Detail(context.Background(), Resource{Kind: Section(-1)}); err == nil || len(r.calls) != 1 {
		t.Fatal("changed context was not blocked", r.calls, err)
	}
	deadline := &diskDeadlineRunner{}
	d = Docker{Exec: deadline, Endpoint: Endpoint{Host: "unix:///example.test"}}
	if _, err = d.Detail(context.Background(), Resource{Kind: Section(-1)}); err != nil || deadline.deadline.IsZero() || time.Until(deadline.deadline) > 15*time.Second {
		t.Fatal("whole request deadline missing", deadline.deadline, err)
	}
	if !errors.Is(deadline.ctx.Err(), context.Canceled) {
		t.Fatal("deadline context not released")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = d.Detail(ctx, Resource{Kind: Section(-1)}); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation not propagated", err)
	}
}

func TestDiskUsageRejectsMalformedKnownFields(t *testing.T) {
	for _, field := range []string{"Type", "TotalCount", "Active", "Size", "Reclaimable"} {
		for _, value := range []string{`null`, `2`, `true`, `[]`, `{}`} {
			t.Run(field+value, func(t *testing.T) {
				r := &recordingRunner{output: []byte(`{"Type":"Images","TotalCount":"1","Active":"0","Size":"2MB","Reclaimable":"2MB","` + field + `":` + value + `}`)}
				d := Docker{Exec: r, Endpoint: Endpoint{Host: "unix:///example.test"}}
				if _, err := d.Detail(context.Background(), Resource{Kind: Section(-1)}); err == nil {
					t.Fatal("accepted wrong known-field type")
				}
			})
		}
	}
	for _, input := range []string{`{}`, `null`, `[]`, `{"Type":"Images"}`, `{"Type":"Images","TotalCount":"1","Active":"0","Size":"2MB","Reclaimable":"2MB"} garbage`} {
		r := &recordingRunner{output: []byte(input)}
		d := Docker{Exec: r, Endpoint: Endpoint{Host: "unix:///example.test"}}
		if _, err := d.Detail(context.Background(), Resource{Kind: Section(-1)}); err == nil {
			t.Fatalf("accepted incomplete JSON: %s", input)
		}
	}
}

func TestDiskUsageReadOnlySummary(t *testing.T) {
	r := &recordingRunner{output: []byte(`{"Type":"Images","TotalCount":"4","Active":"2","Size":"3.4GB","Reclaimable":"1GB (29%)","Unknown":{"nested":[true,null,2]}}
{"Type":"Containers","TotalCount":"2","Active":"1","Size":"12MB","Reclaimable":"6MB (50%)"}
{"Type":"Local Volumes","TotalCount":"1","Active":"1","Size":"2GB","Reclaimable":"0B (0%)"}
{"Type":"Build Cache","TotalCount":"3","Active":"0","Size":"20MB","Reclaimable":"20MB"}`)}
	d := Docker{Exec: r, Endpoint: Endpoint{Host: "unix:///example.test"}}
	out, err := d.Detail(context.Background(), Resource{Kind: Section(-1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Images", "Containers", "Local Volumes", "Build Cache", "Total: 4", "Active: 2", "Size: 3.4GB", "Reclaimable: 1GB (29%)"} {
		if !strings.Contains(out, text) {
			t.Fatalf("missing %q in %s", text, out)
		}
	}
	want := []string{"--host", "unix:///example.test", "system", "df", "--format", "{{json .}}"}
	if len(r.calls) != 1 || !reflect.DeepEqual(r.calls[0], want) {
		t.Fatalf("unsafe argv: %v", r.calls)
	}
	if strings.Contains(out, "Unknown") {
		t.Fatal(out)
	}
}
