package docker

import (
	"context"
	"reflect"
	"testing"
)

func TestVolumeNetworkOperationsResolveStableSecondaryTarget(t *testing.T) {
	ep := Endpoint{Host: "unix:///example.test"}
	runner := &recordingRunner{output: []byte(`"abc123"`)}
	d := Docker{Exec: runner, Endpoint: ep}
	network := Resource{Kind: Networks, Key: "def456", ID: "def456", Target: "def456", Name: "demo-web"}
	for _, tc := range []struct {
		kind string
		v    map[string]string
		want []string
	}{{"volume.create", map[string]string{"name": "demo-web", "driver": "local", "options": `["type=tmpfs","device=tmpfs"]`}, []string{"volume", "create", "--driver", "local", "--opt", "type=tmpfs", "--opt", "device=tmpfs", "--", "demo-web"}}, {"network.create", map[string]string{"name": "demo-web", "driver": "bridge", "subnet": "172.28.0.0/16", "gateway": "172.28.0.1", "internal": "true"}, []string{"network", "create", "--driver", "bridge", "--subnet", "172.28.0.0/16", "--gateway", "172.28.0.1", "--internal", "--", "demo-web"}}, {"network.connect", map[string]string{"container": "sample-worker"}, []string{"network", "connect", "--", "def456", "abc123"}}, {"network.disconnect", map[string]string{"container": "sample-worker"}, []string{"network", "disconnect", "--", "def456", "abc123"}}} {
		t.Run(tc.kind, func(t *testing.T) {
			o, err := d.Prepare(context.Background(), Draft{Kind: tc.kind, Resource: network, Values: tc.v, Endpoint: ep.Identity()})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(o.Args, tc.want) {
				t.Fatalf("%q != %q", o.Args, tc.want)
			}
			if _, err = d.Execute(context.Background(), o); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, v := range []map[string]string{{"name": "demo-web", "driver": "bridge", "subnet": "bad"}, {"name": "--help", "driver": "bridge"}, {"name": "demo-web", "driver": "bridge", "gateway": "not-an-ip"}} {
		if _, err := d.Prepare(context.Background(), Draft{Kind: "network.create", Values: v, Endpoint: ep.Identity()}); err == nil {
			t.Fatal("invalid network accepted", v)
		}
	}
}
