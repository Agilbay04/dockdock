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

func TestParseBuildxCacheUsage(t *testing.T) {
	got, err := parseBuildxCacheUsage([]byte(`{"ID":"record-a","Size":"1.5GB","Reclaimable":true}
{"ID":"record-b","Size":"500MB","Reclaimable":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalCount != 2 || got.ActiveCount != 1 || got.TotalSize != 2_000_000_000 || got.Reclaimable != 1_500_000_000 {
		t.Fatalf("unexpected Buildx cache summary: %+v", got)
	}
}

func TestParseBuildxCacheUsageAcceptsJSONByteStrings(t *testing.T) {
	got, err := parseBuildxCacheUsage([]byte(`{"ID":"record-a","Size":"829889526","Reclaimable":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalSize != 829889526 || got.Reclaimable != 829889526 || got.ActiveCount != 0 {
		t.Fatalf("byte-count string parsed incorrectly: %+v", got)
	}
}

func TestParseBuildxCacheUsageRejectsMalformedReclaimableState(t *testing.T) {
	for _, value := range []string{`null`, `"yes"`, `1`, `[]`, `{}`} {
		t.Run(value, func(t *testing.T) {
			data := []byte(`{"ID":"record-a","Size":10,"Reclaimable":` + value + `}`)
			if _, err := parseBuildxCacheUsage(data); err == nil {
				t.Fatalf("accepted malformed Reclaimable value %s", value)
			}
		})
	}
}

func TestReadBuildxCacheUsagePinsSelectedEndpoint(t *testing.T) {
	r := &budgetRecordingRunner{
		output:        []byte(`{"ID":"record-a","Size":"1000","Reclaimable":true}`),
		inspectOutput: []byte("Name: chosen-builder\nDriver: docker\nNodes:\n Name: chosen-node\n"),
	}
	ep := Endpoint{Context: "chosen", Host: "unix:///example.test"}
	got, err := readBuildxCacheUsage(context.Background(), r, ep)
	if err != nil || got.TotalCount != 1 || got.Reclaimable != 1000 {
		t.Fatal(got, err)
	}
	wantInspect := append(ep.Args(), "buildx", "inspect")
	wantUsage := append(ep.Args(), "buildx", "du", "--builder=chosen-builder", "--format=json")
	if len(r.calls) != 2 || !reflect.DeepEqual(r.calls[0], wantInspect) || !reflect.DeepEqual(r.calls[1], wantUsage) || r.budget != 20*time.Second || r.limit != OutputLimit {
		t.Fatalf("unexpected Buildx requests: calls=%q budget=%s limit=%d", r.calls, r.budget, r.limit)
	}
}

func TestReadBuildxCacheUsageStaysPinnedWhenDefaultChangesAfterInspect(t *testing.T) {
	r := &selectedBuilderSwitchRunner{selected: "chosen-builder", output: []byte(`{"ID":"record-a","Size":"1000","Reclaimable":true}`)}
	ep := Endpoint{Host: "unix:///example.test"}
	got, err := readBuildxCacheUsage(context.Background(), r, ep)
	if err != nil || got.TotalCount != 1 || r.selected != "other-builder" {
		t.Fatalf("selection switch fixture did not run: usage=%+v selected=%q err=%v", got, r.selected, err)
	}
	wantInspect := append(ep.Args(), "buildx", "inspect")
	wantUsage := append(ep.Args(), "buildx", "du", "--builder=chosen-builder", "--format=json")
	if len(r.calls) != 2 || !reflect.DeepEqual(r.calls[0], wantInspect) || !reflect.DeepEqual(r.calls[1], wantUsage) {
		t.Fatalf("cache read followed a changed default instead of the captured builder: %q", r.calls)
	}
}

type selectedBuilderSwitchRunner struct {
	selected string
	output   []byte
	calls    [][]string
}

func (r *selectedBuilderSwitchRunner) Run(context.Context, ...string) ([]byte, error) {
	return nil, errors.New("unexpected unbudgeted command")
}

func (r *selectedBuilderSwitchRunner) RunWithBudget(_ context.Context, _ time.Duration, _ int, _ bool, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{}, args...))
	if len(args) >= 2 && args[len(args)-2] == "buildx" && args[len(args)-1] == "inspect" {
		selected := r.selected
		r.selected = "other-builder"
		return []byte("Name: " + selected + "\nDriver: docker\n"), nil
	}
	return r.output, nil
}

type budgetRecordingRunner struct {
	args          []string
	calls         [][]string
	output        []byte
	inspectOutput []byte
	budget        time.Duration
	limit         int
}

func (r *budgetRecordingRunner) Run(context.Context, ...string) ([]byte, error) {
	return nil, errors.New("unexpected unbudgeted command")
}

func (r *budgetRecordingRunner) RunWithBudget(_ context.Context, budget time.Duration, limit int, _ bool, args ...string) ([]byte, error) {
	r.args = append([]string{}, args...)
	r.calls = append(r.calls, append([]string{}, args...))
	r.budget, r.limit = budget, limit
	if len(args) >= 2 && args[len(args)-2] == "buildx" && args[len(args)-1] == "inspect" {
		return r.inspectOutput, nil
	}
	return r.output, nil
}

func TestBuildxCacheSummaryReplacesEngineUnknown(t *testing.T) {
	engine := "Images\n  Total: 2 · Active: 1\n\nBuild Cache\n  Unknown (not reported by Docker)\n\nRead-only snapshot."
	got, err := buildxCacheSummary(engine, []byte(`{"ID":"record-a","Size":1000,"Reclaimable":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Build Cache\n  Total: 1 · Active: 0") || !strings.Contains(got, "Reclaimable: 1kB") || strings.Contains(got, "Build Cache\n  Unknown") {
		t.Fatalf("Buildx cache not displayed in disk usage: %s", got)
	}
}

func TestParseBuildxCacheUsageRejectsMalformedRecords(t *testing.T) {
	for _, input := range []string{
		`{"ID":"","Size":"1GB","Reclaimable":true}`,
		`{"ID":"record-a","Size":"not-a-size","Reclaimable":true}`,
		`{"ID":"record-a","Size":"1GB","Reclaimable":"yes"}`,
		`{"ID":"record-a","Size":"1GB"}`,
		`{} trailing`,
	} {
		if _, err := parseBuildxCacheUsage([]byte(input)); err == nil {
			t.Fatalf("accepted malformed Buildx record %q", input)
		}
	}
}
