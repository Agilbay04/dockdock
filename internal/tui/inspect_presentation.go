package tui

import (
	"strings"

	"dockdock/internal/docker"
	"dockdock/internal/safetext"
)

// Format only successful whitelisted Detail/Stats results, never logs, source,
// operation output or errors. Scalars remain intact, including commas. Typed
// arrays replace only the exact aggregate produced from the captured resource;
// mismatched/future backend text is retained verbatim (indented), not guessed.
func detailPresentation(r docker.Resource, text string, stats bool) string {
	text = safetext.Safe(text)
	title := map[docker.Section]string{docker.Containers: "CONTAINER DETAILS", docker.Images: "IMAGE DETAILS", docker.Volumes: "VOLUME DETAILS", docker.Networks: "NETWORK DETAILS", docker.Compose: "COMPOSE DETAILS"}[r.Kind]
	labels := map[string]string{"ExitCode": "Exit code"}
	if stats {
		title = "CONTAINER STATS"
		labels = map[string]string{"CPUPerc": "CPU", "MemUsage": "Memory usage", "MemPerc": "Memory", "NetIO": "Network I/O", "BlockIO": "Block I/O", "PIDs": "Processes"}
	}
	type arrayBlock struct {
		original, heading string
		entries           []string
		start, lineCount  int
	}
	var blocks []arrayBlock
	if !stats {
		switch r.Kind {
		case docker.Containers:
			entries := []string{docker.PortsText(r)}
			if r.PortsKnown && len(r.Ports) > 0 {
				entries = nil
				for _, p := range r.Ports {
					entries = append(entries, bindingText(p))
				}
			}
			blocks = append(blocks, arrayBlock{original: "Ports: " + docker.PortsText(r), heading: "PORTS", entries: entries})
		case docker.Images:
			var original strings.Builder
			original.WriteString("Usage: " + docker.UsageText(r))
			entries := []string{docker.UsageText(r)}
			for _, c := range r.Usage.Containers {
				value := c.Name + " · " + c.State + " · " + c.ID
				original.WriteString("\nContainer: " + value)
				entries = append(entries, value)
			}
			blocks = append(blocks, arrayBlock{original: original.String(), heading: "USAGE", entries: entries})
		case docker.Compose:
			if r.Project != nil {
				blocks = append(blocks, arrayBlock{original: "Files: " + strings.Join(r.Project.Files, ", "), heading: "FILES", entries: r.Project.Files})
			}
		}
	}
	// Find an exact line-bounded aggregate once. Rechecking/sanitizing a large
	// usage array per input line makes fallback formatting quadratic.
	if len(blocks) > 0 {
		padded := "\n" + text + "\n"
		for i := range blocks {
			b := &blocks[i]
			original := safetext.Safe(b.original)
			b.start = -1
			b.lineCount = strings.Count(original, "\n") + 1
			if pos := strings.Index(padded, "\n"+original+"\n"); pos >= 0 {
				b.start = strings.Count(text[:pos], "\n")
			}
		}
	}
	out := []string{title}
	indent := func(s string) string { return "  " + strings.ReplaceAll(safetext.Safe(s), "\n", "\n  ") }
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		matched := false
		for _, b := range blocks {
			if i == b.start {
				out = append(out, "", b.heading)
				for _, entry := range b.entries {
					out = append(out, indent(entry))
				}
				i += b.lineCount - 1
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		line := lines[i]
		key, value, ok := strings.Cut(line, ": ")
		if label, found := labels[key]; ok && found {
			line = label + ": " + value
		}
		out = append(out, indent(line))
	}
	return strings.Join(out, "\n")
}
