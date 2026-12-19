package docker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSDKMountExplicitBooleanValidation(t *testing.T) {
	for _, key := range []string{"readonly", "ro"} {
		for _, value := range []string{"", "garbage", "yes", "2", "falsee"} {
			spec := "type=bind,source=/fixture,target=/data," + key + "=" + value
			t.Run(key+"="+value, func(t *testing.T) {
				if got, err := parseSDKMounts([]string{spec}); err == nil {
					t.Errorf("invalid explicit boolean accepted: %+v", got)
				}
				var creates atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/_ping" {
						w.Header().Set("API-Version", "1.45")
						return
					}
					creates.Add(1)
					w.Header().Set("Content-Type", "application/json")
					w.Write([]byte(`{"Id":"created"}`))
				}))
				defer srv.Close()
				a, err := newSDKAdapter(srv.URL, srv.Client())
				if err != nil {
					t.Fatal(err)
				}
				defer a.Close()
				b, _ := json.Marshal([]string{spec})
				o := Operation{Draft: Draft{Kind: "container.create", Values: map[string]string{"image": "fixture:test", "mounts": string(b)}}}
				o.seal = operationSeal(o)
				d := sdkDispatcher{adapter: a, validate: func(context.Context, Operation) error { return nil }, invalidate: func() {}}
				_, handled, err := d.execute(context.Background(), o)
				if !handled || err == nil || creates.Load() != 0 {
					t.Errorf("invalid mount dispatch: handled=%v err=%v requests=%d", handled, err, creates.Load())
				}
			})
		}
	}
}

func TestParseSDKMountBooleanValidForms(t *testing.T) {
	for _, key := range []string{"readonly", "ro"} {
		for _, tc := range []struct {
			suffix string
			want   bool
		}{
			{"", true}, {"=1", true}, {"=t", true}, {"=T", true}, {"=true", true}, {"=TRUE", true}, {"=True", true},
			{"=0", false}, {"=f", false}, {"=F", false}, {"=false", false}, {"=FALSE", false}, {"=False", false},
		} {
			spec := "type=bind,source=/fixture,target=/data," + key + tc.suffix
			got, err := parseSDKMounts([]string{spec})
			if err != nil || len(got) != 1 || got[0].ReadOnly != tc.want {
				t.Errorf("%s: got=%+v err=%v want readonly=%v", spec, got, err, tc.want)
			}
		}
	}
}

func TestPrepareRejectsInvalidMountBooleanBeforeImageLookup(t *testing.T) {
	for _, kind := range []string{"container.create", "container.run"} {
		for _, value := range []string{"", "garbage", "2"} {
			runner := &recordingRunner{output: []byte(`"sha256:fixture"`)}
			ep := Endpoint{Host: "unix:///fixture"}
			d := Docker{Exec: runner, Endpoint: ep}
			raw, _ := json.Marshal([]string{"type=bind,source=/fixture,target=/data,ro=" + value})
			_, err := d.Prepare(context.Background(), Draft{Kind: kind, Endpoint: ep.Identity(), Values: map[string]string{"image": "fixture:test", "mounts": string(raw)}})
			if err == nil || len(runner.calls) != 0 {
				t.Errorf("%s ro=%q: err=%v image lookups=%d", kind, value, err, len(runner.calls))
			}
		}
	}
}

func TestParseSDKMountsRejectsMissingRequiredValues(t *testing.T) {
	for _, spec := range []string{
		"target",
		"target=",
		"type=,target=/data",
		"type,target=/data",
		"source,target=/data",
		"source=,target=/data",
	} {
		t.Run(spec, func(t *testing.T) {
			if _, err := parseSDKMounts([]string{spec}); err == nil {
				t.Fatalf("parseSDKMounts(%q) accepted missing key value", spec)
			}
		})
	}
}

func TestParseSDKMountsAcceptsValidMount(t *testing.T) {
	got, err := parseSDKMounts([]string{"type=bind,source=/tmp/data,target=/data,readonly"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Source != "/tmp/data" || got[0].Target != "/data" || !got[0].ReadOnly {
		t.Fatalf("unexpected parsed mount: %+v", got)
	}
}
