package docker

import (
	"context"
	"testing"
)

func TestEnrichListPreservesBaseRows(t *testing.T) {
	for _, section := range []Section{Containers, Images} {
		runner := &metadataRunner{}
		d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}}
		base, err := d.ListBase(context.Background(), section)
		if err != nil {
			t.Fatal(err)
		}
		got, err := d.EnrichList(context.Background(), section, base)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(base) {
			t.Fatal(got)
		}
		for i := range base {
			if base[i].MetadataError != "Metadata pending" {
				t.Fatal("modified published base row")
			}
			if got[i].MetadataError != "" || got[i].Key != base[i].Key || got[i].Target != base[i].Target {
				t.Fatalf("enrichment lost identity or pending flag: %+v", got[i])
			}
			if section == Containers && !got[i].PortsKnown {
				t.Fatal(got[i])
			}
			if section == Images && !got[i].Usage.Known {
				t.Fatal(got[i])
			}
		}
	}
}

func TestEnrichmentSharesContainerSnapshotAcrossSections(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	containers, _ := d.ListBase(context.Background(), Containers)
	enriched, err := d.EnrichList(context.Background(), Containers, containers)
	if err != nil || !enriched[0].PortsKnown {
		t.Fatal(enriched, err)
	}
	images, _ := d.ListBase(context.Background(), Images)
	images, err = d.EnrichList(context.Background(), Images, images)
	if err != nil || !images[0].Usage.Known {
		t.Fatal(images, err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("snapshot not shared: got %d processes, want 3", len(runner.calls))
	}
	// Published results must not share mutable slices with cache or one another.
	images[0].Usage.Containers[0].Name = "changed"
	again, _ := d.EnrichList(context.Background(), Images, images)
	if again[0].Usage.Containers[0].Name == "changed" {
		t.Fatal("mutable cache escaped")
	}
	// Legacy synchronous list remains fresh, even with a populated read cache.
	_, _ = d.List(context.Background(), Images)
	if len(runner.calls) != 6 {
		t.Fatalf("legacy list reused cached authority: %d calls", len(runner.calls))
	}
}

func TestEnrichmentMissingIdentityCannotRetainKnownMetadata(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	base, _ := d.ListBase(context.Background(), Containers)
	_, _ = d.EnrichList(context.Background(), Containers, base)
	stale := []Resource{{Kind: Containers, ID: "new-id", Key: "new-id", Health: "healthy", ImageID: "old", PortsKnown: true, Ports: []Port{{HostPort: "80"}}}}
	got, err := d.EnrichList(context.Background(), Containers, stale)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Health != "unknown" || got[0].PortsKnown || len(got[0].Ports) != 0 || got[0].ImageID != "" || got[0].MetadataError == "" {
		t.Fatalf("stale metadata retained: %+v", got[0])
	}
}

func TestEmptyContainerEnrichmentDoesNotRelist(t *testing.T) {
	calls := 0
	d := Docker{Exec: runnerFunc(func(context.Context, ...string) ([]byte, error) { calls++; return nil, nil }), Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	base, err := d.ListBase(context.Background(), Containers)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.EnrichList(context.Background(), Containers, base)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("empty base was listed twice: %d", calls)
	}
}

func TestSubsetEnrichmentCannotEstablishImageUnused(t *testing.T) {
	runner := &metadataRunner{}
	d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}, reads: &readState{}}
	base, _ := d.ListBase(context.Background(), Containers)
	// UI subsets or caller-supplied rows do not prove all-container completeness.
	_, _ = d.EnrichList(context.Background(), Containers, base[:0])
	images, _ := d.ListBase(context.Background(), Images)
	got, err := d.EnrichList(context.Background(), Images, images)
	if err != nil {
		t.Fatal(err)
	}
	if UsageText(got[0]) == "Unused" || len(got[0].Usage.Containers) != 2 {
		t.Fatal("subset established false-unused", got)
	}
}

func TestNonProgressiveSectionsRemainComplete(t *testing.T) {
	for _, section := range []Section{Volumes, Networks, Compose} {
		t.Run(section.String(), func(t *testing.T) {
			dir := t.TempDir()
			calls := 0
			d := Docker{Endpoint: Endpoint{Host: "unix:///example.test"}, Store: &Registry{Path: dir + "/registry.json"}, Exec: runnerFunc(func(_ context.Context, args ...string) ([]byte, error) {
				calls++
				switch section {
				case Volumes:
					return []byte(`{"Name":"demo","Driver":"local"}`), nil
				case Networks:
					return []byte(`{"ID":"network-demo","Name":"demo","Driver":"bridge","Scope":"local"}`), nil
				default:
					if len(args) > 3 && args[2] == "compose" {
						return []byte(`[]`), nil
					}
					return nil, nil
				}
			})}
			got, err := d.ListBase(context.Background(), section)
			if err != nil {
				t.Fatal(err)
			}
			before := calls
			enriched, err := d.EnrichList(context.Background(), section, got)
			if err != nil || calls != before || len(enriched) != len(got) {
				t.Fatal("unexpected enrichment I/O", err, calls, before)
			}
			for _, row := range got {
				if row.MetadataError != "" {
					t.Fatal("complete list marked pending", row)
				}
			}
		})
	}
}

func TestListBaseDefersMetadata(t *testing.T) {
	for _, section := range []Section{Containers, Images} {
		runner := &metadataRunner{}
		d := Docker{Exec: runner, Endpoint: Endpoint{Host: "unix:///example.test"}}
		rows, err := d.ListBase(context.Background(), section)
		if err != nil || len(rows) != 2 {
			t.Fatal(rows, err)
		}
		if len(runner.calls) != 1 {
			t.Fatalf("base performed enrichment: %d calls", len(runner.calls))
		}
		for _, row := range rows {
			if row.Health != "unknown" || row.Usage.Known || row.PortsKnown || row.MetadataError != "Metadata pending" {
				t.Fatalf("unsafe pending row: %+v", row)
			}
		}
	}
}
