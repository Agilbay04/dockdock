package docker

import (
	"context"
	"testing"
)

func TestSDKExecFacadeRejectsUnapprovedOperation(t *testing.T) {
	d := Docker{Endpoint: Endpoint{Host: "unix:///nonexistent"}}
	o := Operation{Draft: Draft{Kind: "container.exec", Endpoint: d.Endpoint.Identity()}, Interactive: true}
	if _, err := d.StartInteractiveExec(context.Background(), o, 24, 80); err == nil {
		t.Fatal("unsealed operation was accepted")
	}
}
