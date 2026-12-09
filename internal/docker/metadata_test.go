package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"text/template"
)

type metadataRunner struct {
	calls   [][]string
	fail    bool
	partial bool
}

func (r *metadataRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	r.calls = append(r.calls, args)
	if strings.Contains(strings.Join(args, " "), "container ls") {
		return []byte(`{"ID":"container-full-a","Names":"worker","State":"exited","Image":"alias:tag"}` + "\n" + `{"ID":"container-full-b","Names":"new","State":"created","Image":"other:tag"}`), nil
	}
	if strings.Contains(strings.Join(args, " "), "image ls") {
		return []byte(`{"ID":"sha256:` + strings.Repeat("a", 64) + `","Repository":"different","Tag":"tag"}` + "\n" + `{"ID":"sha256:` + strings.Repeat("b", 64) + `","Repository":"free","Tag":"tag"}`), nil
	}
	if r.fail {
		return nil, fmt.Errorf("unavailable")
	}
	text := `{"ID":"container-full-a","Name":"/worker","ImageID":"sha256:` + strings.Repeat("a", 64) + `","State":"exited","Health":"unhealthy","Ports":{"80/tcp":[{"HostIp":"::1","HostPort":"8080"}],"53/udp":null},"Exposed":{"80/tcp":{},"53/udp":{},"443/tcp":{}}}`
	if !r.partial {
		text += "\n" + `{"ID":"container-full-b","Name":"/new","ImageID":"sha256:` + strings.Repeat("a", 64) + `","State":"created","Health":"no-healthcheck","Ports":{},"Exposed":{}}`
	}
	return []byte(text), nil
}

func TestMetadataWhitelistedBatchPortsAndHealth(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}}
	rows, err := d.List(context.Background(), Containers)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	var worker Resource
	for _, r := range rows {
		if r.Name == "worker" {
			worker = r
		}
	}
	if worker.Health != "unhealthy" || !worker.PortsKnown || len(worker.Ports) != 3 {
		t.Fatalf("metadata missing: %+v", worker)
	}
	text := PortsText(worker)
	if !strings.Contains(text, "[::1]:8080→80/tcp") || !strings.Contains(text, "53/udp (exposed)") {
		t.Fatal(text)
	}
	if len(runner.calls) != 2 {
		t.Fatal("per-row inspect", runner.calls)
	}
	call := strings.Join(runner.calls[1], " ")
	if strings.Contains(call, ".Config.Env") || strings.Contains(call, "json .State.Health}}") {
		t.Fatal("not whitelisted", call)
	}
}

func TestMetadataHealthTemplateHandlesMissingHealthField(t *testing.T) {
	jsonValue := func(value any) (string, error) {
		encoded, err := json.Marshal(value)
		return string(encoded), err
	}
	tmpl, err := template.New("health").Funcs(template.FuncMap{"json": jsonValue}).Option("missingkey=error").Parse(metadataHealthTemplate)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		state map[string]any
		want  string
	}{{"no healthcheck", map[string]any{"Status": "running"}, `"no-healthcheck"`}, {"healthy", map[string]any{"Status": "running", "Health": map[string]any{"Status": "healthy"}}, `"healthy"`}} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			if err := tmpl.Execute(&output, map[string]any{"State": tc.state}); err != nil {
				t.Fatal(err)
			}
			if output.String() != tc.want {
				t.Fatalf("got %s, want %s", output.String(), tc.want)
			}
		})
	}
}

func TestImageUsageFullIDAllContainersAndUnknown(t *testing.T) {
	for _, mode := range []string{"complete", "failed", "partial"} {
		t.Run(mode, func(t *testing.T) {
			runner := &metadataRunner{fail: mode == "failed", partial: mode == "partial"}
			d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}}
			rows, err := d.List(context.Background(), Images)
			if err != nil || len(rows) != 2 {
				t.Fatal(rows, err)
			}
			var used, unused Resource
			for _, r := range rows {
				if r.Name == "different:tag" {
					used = r
				} else {
					unused = r
				}
			}
			if mode == "complete" {
				if !used.Usage.Known || len(used.Usage.Containers) != 2 || UsageText(unused) != "Unused" {
					t.Fatal(used, unused)
				}
			} else {
				if used.Usage.Known || unused.Usage.Known || !strings.Contains(UsageText(unused), "Unknown") {
					t.Fatal("false unused", used, unused)
				}
			}
		})
	}
}
