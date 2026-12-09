package tui

import (
	"dockdock/internal/docker"
)

// visualSections is the single source for sidebar numbers and keyboard traversal.
var visualSections = [...]docker.Section{docker.Containers, docker.Compose, docker.Images, docker.Volumes, docker.Networks}

func visualNumber(s docker.Section) int {
	for i, v := range visualSections {
		if v == s {
			return i + 1
		}
	}
	return 1
}

func adjacentSection(s docker.Section, delta int) docker.Section {
	return visualSections[(visualNumber(s)-1+delta+len(visualSections))%len(visualSections)]
}
