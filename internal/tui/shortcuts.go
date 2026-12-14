package tui

import (
	"strings"

	"dockdock/internal/docker"
)

type actionBinding struct{ key, label, kind string }

func actionBindings(s docker.Section) []actionBinding {
	switch s {
	case docker.Containers:
		return []actionBinding{{"s", "start", "legacy:start"}, {"S", "stop", "legacy:stop"}, {"R", "restart", "legacy:restart"}, {"d", "remove", "legacy:remove"}, {"l", "logs", "view:logs"}, {"t", "stats", "view:stats"}, {"x", "exec", "container.exec"}}
	case docker.Compose:
		return []actionBinding{{"d", "Unregister", "compose.unregister"}, {"n", "Create Compose", "compose.create"}, {"A", "Attach directory", "compose.local.attach"}, {"u", "Up", "compose.up"}, {"D", "Down", "compose.down"}, {"p", "Ps", "compose.ps"}, {"l", "logs", "compose.logs"}, {"x", "exec", "compose.exec"}, {"e", "source", "local:compose.source"}, {"s", "start", "compose.start"}, {"S", "stop", "compose.stop"}, {"R", "restart", "compose.restart"}, {"P", "pull", "compose.pull"}, {"B", "build", "compose.build"}}
	case docker.Images:
		return []actionBinding{{"p", "pull", "image.pull"}, {"h", "history", "image.history"}, {"b", "build", "image.build"}, {"T", "tag", "image.tag"}, {"P", "push", "image.push"}, {"d", "remove", "legacy:remove"}}
	case docker.Volumes:
		return []actionBinding{{"n", "create", "volume.create"}, {"d", "remove", "legacy:remove"}}
	case docker.Networks:
		return []actionBinding{{"n", "create", "network.create"}, {"c", "connect", "network.connect"}, {"C", "disconnect", "network.disconnect"}, {"d", "remove", "legacy:remove"}}
	}
	return nil
}

func actionBar(s docker.Section) string {
	var rows []string
	for _, b := range actionBindings(s) {
		rows = append(rows, b.key+" "+b.label)
	}
	return strings.Join(rows, " · ") + " · a Actions · F2 Connections · g Disk Usage · ? help"
}
