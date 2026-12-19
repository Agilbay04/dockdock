package docker

import (
	"context"
	"errors"
	"testing"
)

func TestSDKDispatchGuards(t *testing.T) {
	failure := errors.New("stale endpoint or identity")
	o := Operation{Draft: Draft{Kind: "container.pause"}}
	o.seal = operationSeal(o)
	calls := 0
	invalidations := 0
	d := sdkDispatcher{adapter: &sdkAdapter{}, validate: func(context.Context, Operation) error { calls++; return failure }, invalidate: func() { invalidations++ }}
	_, handled, err := d.execute(context.Background(), o)
	if !handled || !errors.Is(err, failure) || calls != 1 || invalidations != 0 {
		t.Fatalf("handled=%v err=%v calls=%d invalidations=%d", handled, err, calls, invalidations)
	}
	o.Draft.Kind = "container.rename"
	_, handled, err = d.execute(context.Background(), o)
	if !handled || err == nil || calls != 1 {
		t.Fatalf("tampered operation accepted: %v %v", handled, err)
	}
	_, handled, err = d.execute(context.Background(), Operation{Draft: Draft{Kind: "compose.up"}})
	if handled || err != nil {
		t.Fatalf("unexpected fallback: %v %v", handled, err)
	}
}
