package docker

import (
	"context"
	"fmt"
	"time"
)

// EnrichList returns a new row slice; published base rows are never mutated.
// Metadata failures are represented by Unknown fields and MetadataError, not
// missing identities or an inference that an image is unused.
func (d Docker) EnrichList(ctx context.Context, s Section, rows []Resource) (enriched []Resource, enrichErr error) {
	finish := d.performance().begin(phaseEnrichment)
	defer func() { finish(enrichErr) }()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if s < Containers || s > Compose {
		return nil, fmt.Errorf("invalid section")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := append([]Resource(nil), rows...)
	if s == Containers || s == Images {
		var seed []Resource
		if s == Containers {
			seed = result
			if seed == nil {
				seed = []Resource{}
			}
		}
		meta, err := d.readSnapshot(ctx, seed)
		if s == Containers {
			result = applyContainerMetadata(result, meta, err)
		}
		if s == Images {
			result = applyImageUsage(result, meta, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
