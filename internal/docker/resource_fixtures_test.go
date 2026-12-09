package docker

func fixtureRows() []Resource {
	return []Resource{{Kind: Containers, Key: "abc123", ID: "abc123", Target: "abc123", Name: "demo-web", State: "exited"}, {Kind: Containers, Key: "def456", ID: "def456", Target: "def456", Name: "sample-worker", State: "exited"}}
}
