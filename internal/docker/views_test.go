package docker

import (
	"context"
	"strings"
	"testing"
)

func TestSelectedViewsWhitelistAndBounds(t *testing.T) {
	r := &recordingRunner{output: []byte(`{"ID":"abc123","Name":"demo-web","Status":"running","Image":"example.test/demo","Env":["TOKEN=hidden"],"Labels":{"secret":"hidden"},"Config":{"Env":["TOKEN=hidden"]}}`)}
	d := Docker{Exec: r, Endpoint: Endpoint{Host: "unix:///example.test"}}
	item := Resource{Kind: Containers, ID: "abc123", Target: "abc123", Name: "demo-web"}
	out, err := d.Detail(context.Background(), item)
	if err != nil || strings.Contains(out, "hidden") || strings.Contains(out, "Env") || !strings.Contains(out, "demo-web") {
		t.Fatal(out, err)
	}
	args := strings.Join(r.calls[0], " ")
	if strings.Contains(args, ".Config.Env") || !strings.Contains(args, "--format") {
		t.Fatal(args)
	}
	r.output = []byte(strings.Repeat("hello\x1b[31m\n", 300))
	out, err = d.Logs(context.Background(), item)
	if err != nil || len(strings.Split(strings.TrimSuffix(out, "\n"), "\n")) > 200 || strings.Contains(out, "\x1b") {
		t.Fatal("logs", len(out), err)
	}
	args = strings.Join(r.calls[len(r.calls)-1], " ")
	if !strings.Contains(args, "--tail 200") || strings.Contains(args, "--follow") {
		t.Fatal(args)
	}
	r.output = []byte(strings.Repeat("x", LogLimit+1))
	_, err = d.Logs(context.Background(), item)
	if err == nil {
		t.Fatal("unbounded logs")
	}
	r.output = []byte(`{"CPUPerc":"1.0%","MemUsage":"10MiB / 1GiB","PIDs":"2","Env":"hidden"}`)
	out, err = d.Stats(context.Background(), item)
	if err != nil || !strings.Contains(out, "1.0%") || strings.Contains(out, "hidden") {
		t.Fatal(out, err)
	}
	if _, err = d.Logs(context.Background(), Resource{Kind: Images}); err == nil {
		t.Fatal("image logs allowed")
	}
}
