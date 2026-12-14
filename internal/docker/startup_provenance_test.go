package docker

import (
	"context"
	"testing"
)

func TestStartupOfferPreservesEndpointSelectionProvenance(t *testing.T) {
	for _, tc := range []struct {
		name, explicit string
		env            []string
		want           bool
	}{
		{"implicit-default", "", nil, true},
		{"cli-default", "default", nil, false},
		{"env-default", "", []string{"DOCKER_CONTEXT=default"}, false},
		{"cli-named", "lab", nil, false},
		{"env-host", "", []string{"DOCKER_HOST=unix:///example.test/docker.sock"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ep, err := ResolveEndpoint(context.Background(), &recordingRunner{}, tc.explicit, tc.env)
			if err != nil {
				t.Fatal(err)
			}
			offer, ok := any(Docker{Endpoint: ep}).(interface{ ShouldOfferLastConnection() bool })
			if !ok {
				t.Fatal("Docker loses launch selection provenance: no offer policy")
			}
			if got := offer.ShouldOfferLastConnection(); got != tc.want {
				t.Fatalf("offer=%v want %v", got, tc.want)
			}
		})
	}
}
