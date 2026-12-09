package docker

import (
	"context"
	"fmt"
)

func (d Docker) requireUnusedComposeName(ctx context.Context, name string) error {
	rows, err := d.composeProjects(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Name == name {
			return fmt.Errorf("Compose project name already exists on this endpoint; select it and use Source to associate files")
		}
	}
	return nil
}
