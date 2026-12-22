package docker

import (
	"strconv"
	"strings"
)

const composeServerConflict = "same-name source conflict"

// ComposeLifecycleUnavailable reports why an aggregate discovery state does
// not permit a state-sensitive verb. It does not establish per-service state.
func ComposeLifecycleUnavailable(verb, state string) string {
	if verb != "" && state == composeServerConflict {
		return "The same-name Docker project does not match the registered server directory and ordered files"
	}
	switch verb {
	case "start", "down", "stop", "restart", "exec":
	default:
		return ""
	}
	existing, running, startable := composeLifecycleState(state)
	if !existing {
		return "Existing project resources unknown; use Up or Ps first"
	}
	if verb == "start" && !startable {
		return "No known stopped services to start; use Ps for exact service state"
	}
	if (verb == "stop" || verb == "restart" || verb == "exec") && !running {
		return "No known running services; use Ps for exact service state"
	}
	return ""
}

func composeLifecycleState(state string) (existing, running, startable bool) {
	switch state {
	case "discovered": // Container labels establish existence, not lifecycle.
		return true, false, false
	case "stopped":
		return true, false, true
	}
	for _, part := range strings.Split(state, ",") {
		verb, count, ok := strings.Cut(strings.TrimSpace(part), "(")
		if !ok || !strings.HasSuffix(count, ")") {
			return false, false, false
		}
		n, err := strconv.Atoi(strings.TrimSuffix(count, ")"))
		if err != nil || n <= 0 {
			return false, false, false
		}
		switch verb {
		case "running":
			running = true
		case "exited", "created", "dead":
			startable = true
		case "paused", "restarting", "removing":
		default:
			return false, false, false
		}
		existing = true
	}
	return existing, running, startable
}
