package docker

import (
	"testing"
)

func TestComposeChildCannotInheritOrphanRemoval(t *testing.T) {
	d := Docker{Exec: Process{Path: "/example.test/docker", Env: []string{"A=B", "COMPOSE_REMOVE_ORPHANS=true"}}}
	p, ok := d.operationExecutor(Operation{Draft: Draft{Kind: "compose.down"}}).(Process)
	if !ok {
		t.Fatal("missing process boundary")
	}
	found := false
	for _, v := range p.Env {
		if v == "COMPOSE_REMOVE_ORPHANS=true" {
			t.Fatal("inherited unsafe orphan removal")
		}
		if v == "COMPOSE_REMOVE_ORPHANS=false" {
			found = true
		}
	}
	if !found {
		t.Fatal("Compose .env must not enable implicit orphan deletion")
	}
}
