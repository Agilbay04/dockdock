package tui

import (
	"fmt"
	"net"
	"strings"

	"dockdock/internal/docker"
	"dockdock/internal/safetext"
	"github.com/charmbracelet/x/ansi"
)

// displayID never changes the captured resource or operation target.
func displayID(id string) string {
	raw := strings.TrimPrefix(id, "sha256:")
	if len(raw) >= 12 {
		hex := true
		for _, c := range raw {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				hex = false
				break
			}
		}
		if hex {
			return raw[:12]
		}
	}
	return id
}

func knownValue(s string) string {
	if s == "" {
		return "Unknown"
	}
	return s
}

// metaDisplay controls how unknown metadata renders. Rows may temporarily lack
// enrichment (pending) or lack it because verification failed (failed); both
// states use quiet placeholders instead of loud unknown values.
type metaDisplay int

const (
	metaCurrent metaDisplay = iota
	metaPending
	metaFailed
)

func metaValue(known string, meta metaDisplay) string {
	if meta != metaCurrent {
		return "—"
	}
	return known
}

// imageRowText is the resource table's usage line for an image row.
func imageRowText(r docker.Resource, meta metaDisplay) string {
	if meta == metaPending {
		return "loading metadata…"
	}
	if meta == metaFailed {
		return "—"
	}
	return docker.UsageText(r)
}

// Names are not IDs, even when they consist entirely of hexadecimal digits.
// Docker's dangling image reference is the sole explicitly ID-valued name.
func selectedName(r docker.Resource) string {
	if r.Kind == docker.Images && r.Name == r.ID && len(strings.TrimPrefix(r.ID, "sha256:")) == 64 {
		return displayID(r.ID)
	}
	return r.Name
}

func selectedFields(r docker.Resource) []string {
	return selectedFieldsMeta(r, metaCurrent)
}

func selectedFieldsMeta(r docker.Resource, meta metaDisplay) []string {
	if r.Target == "" {
		return []string{"No resource selected"}
	}
	var lines []string
	nameLabel := "Name"
	if r.Kind == docker.Images {
		nameLabel = "Reference"
	}
	if r.Kind == docker.Compose {
		nameLabel = "Project"
	}
	lines = append(lines, nameLabel+": "+selectedName(r))
	if r.Kind != docker.Volumes && r.Kind != docker.Compose {
		lines = append(lines, "ID: "+displayID(r.ID))
	}
	switch r.Kind {
	case docker.Containers:
		lines = append(lines, "State: "+knownValue(r.State), "Health: "+metaValue(docker.HealthEnum(r.Health), meta), "", "Image / status: "+knownValue(r.Summary), "Ports: "+metaValue(portCounts(r), meta))
	case docker.Images:
		lines = append(lines, "", "Size: "+knownValue(r.Summary), "Usage: "+metaValue(docker.UsageText(r), meta))
	case docker.Volumes:
		lines = append(lines, "", "Driver: "+knownValue(r.Summary))
	case docker.Networks:
		driver, scope, _ := strings.Cut(r.Summary, " · ")
		lines = append(lines, "", "Driver: "+knownValue(driver), "Scope: "+knownValue(scope))
	case docker.Compose:
		source, directory, files := "Unknown", "Unknown", "Unknown"
		if p := r.Project; p != nil {
			source = "Discovered"
			if p.Registered {
				source = "Registered"
			}
			if p.SourceScope == docker.ComposeSourceServer {
				source = "Registered on SSH server"
			}
			directory = knownValue(p.Directory)
			files = fmt.Sprint(len(p.Files))
		}
		lines = append(lines, "State: "+knownValue(r.State), "", "Source: "+source, "Directory: "+directory, "Files: "+files)
	}
	if r.MetadataError != "" {
		lines = append(lines, "", "Metadata: "+r.MetadataError)
	} else if meta == metaPending {
		lines = append(lines, "", "Metadata: loading…")
	}
	return lines
}

// Counts describe bindings (including separate IPv4/IPv6 publications), not
// unique container ports. Exposed entries have no host mapping.
func portCounts(r docker.Resource) string {
	if !r.PortsKnown {
		return "Unknown"
	}
	if len(r.Ports) == 0 {
		return "None"
	}
	published, exposed := 0, 0
	for _, p := range r.Ports {
		if p.HostPort != "" {
			published++
		} else {
			exposed++
		}
	}
	return fmt.Sprintf("%d published / %d exposed", published, exposed)
}

func containerSecondary(r docker.Resource, width int, meta metaDisplay) string {
	if meta == metaPending {
		return "loading metadata…"
	}
	if meta == metaFailed {
		return "Health: — · Ports: —"
	}
	text := "Health: " + docker.HealthEnum(r.Health) + " · Ports: " + portCounts(r)
	if ansi.StringWidth(text) > width {
		text = docker.HealthEnum(r.Health) + " · Ports: " + portCounts(r)
	}
	if ansi.StringWidth(text) > width {
		text = docker.HealthEnum(r.Health) + " · " + portCounts(r)
	}
	return text
}

func bindingText(p docker.Port) string {
	target := p.ContainerPort + "/" + p.Protocol
	if p.HostPort == "" {
		return target + " (exposed)"
	}
	return net.JoinHostPort(p.HostIP, p.HostPort) + "→" + target
}

// Core fields (including metadata warnings) always take precedence over optional
// bindings/consumers. The reserved navigation row can carry overflow when there
// is no spare body row; only blank separators may be removed to make room.
func selectedLines(r docker.Resource, width, capacity int) (lines []string, hint string, fits bool) {
	return selectedLinesMeta(r, width, capacity, metaCurrent)
}

func selectedLinesMeta(r docker.Resource, width, capacity int, meta metaDisplay) (lines []string, hint string, fits bool) {
	lines = selectedFieldsMeta(r, meta)
	hint = "↵ Inspect · full details"
	total, limit := 0, 0
	if r.Target != "" {
		switch r.Kind {
		case docker.Images:
			total = len(r.Usage.Containers)
			limit = min(3, total)
		case docker.Containers:
			if r.PortsKnown {
				total = len(r.Ports)
				limit = total
			}
		}
	}
	reserve := 0
	if total > 0 {
		reserve = 1
	}
	for i := len(lines) - 1; i >= 0 && len(lines)+reserve > capacity; i-- {
		if lines[i] == "" {
			lines = append(lines[:i], lines[i+1:]...)
		}
	}
	if len(lines) > capacity {
		return lines, hint, false
	}
	shown := 0
	for shown < limit {
		var entry []string
		if r.Kind == docker.Containers {
			// Bindings wrap atomically: no address can be partly clipped.
			entry = wrap("  "+bindingText(r.Ports[shown]), width)
		} else {
			user := r.Usage.Containers[shown]
			entry = []string{"  " + user.Name + " · " + user.State}
		}
		reserve = 0
		if shown+1 < total {
			reserve = 1
		}
		if len(lines)+len(entry)+reserve > capacity {
			break
		}
		lines = append(lines, entry...)
		shown++
	}
	if shown < total {
		overflow := fmt.Sprintf("+%d more · Inspect", total-shown)
		if len(lines) < capacity {
			lines = append(lines, overflow)
		} else {
			hint = overflow + " ↵"
		}
	}
	return lines, hint, true
}

func drawSelected(c *canvas, r docker.Resource, x, y, w, h int) {
	drawSelectedMeta(c, r, x, y, w, h, metaCurrent)
}

func drawSelectedMeta(c *canvas, r docker.Resource, x, y, w, h int, meta metaDisplay) {
	if h < 3 {
		return
	}
	fields, hint, fits := selectedLinesMeta(r, w-4, h-3, meta)
	if h < 10 || !fits {
		summary, title := "No resource selected", "SELECTED"
		if r.Target != "" {
			title = "SELECTED · Inspect ↵"
			value := r.State
			if r.Kind == docker.Images {
				value = imageRowText(r, meta)
			}
			if r.Kind == docker.Volumes || r.Kind == docker.Networks {
				value = r.Summary
			}
			summary = selectedName(r)
			if value != "" {
				summary += " · " + value
			}
		}
		compact := []string{summary}
		if r.Target != "" && r.MetadataError != "" {
			// Even a one-row summary must visibly disclose incomplete metadata.
			if h == 3 {
				title = "Metadata ! · Inspect ↵"
			} else {
				compact = append(compact, "Metadata: "+r.MetadataError)
			}
		} else if r.Target != "" && meta == metaPending && h > 3 {
			compact = append(compact, "Metadata: loading…")
		}
		if r.Target != "" {
			if r.Kind == docker.Containers {
				compact = append(compact, "Health: "+metaValue(docker.HealthEnum(r.Health), meta), "Ports: "+metaValue(portCounts(r), meta))
			}
			if r.Kind == docker.Images {
				compact = append(compact, "Size: "+knownValue(r.Summary), "Usage: "+metaValue(docker.UsageText(r), meta))
			}
		}
		compact = compact[:min(len(compact), h-2)]
		c.box(x, y, w, len(compact)+2, title)
		for i, line := range compact {
			style := slate
			if strings.HasPrefix(line, "Metadata: ") {
				style = warning
			}
			c.put(x+2, y+1+i, w-4, line, style)
		}
		return
	}
	h = min(h, len(fields)+4)
	c.box(x, y, w, h, "SELECTED")
	capacity := h - 3
	for i, line := range fields {
		if i >= capacity {
			break
		}
		label, value, ok := strings.Cut(safetext.OneLine(line), ": ")
		if ok {
			label += ": "
			// Keep values separate from label color without changing clipping geometry.
			labelW := min(len(label), w-4)
			c.put(x+2, y+1+i, labelW, label, muted)
			c.put(x+2+labelW, y+1+i, w-4-labelW, value, slate)
		} else {
			c.put(x+2, y+1+i, w-4, line, slate)
		}
	}
	if r.Target != "" {
		c.put(x+2, y+h-2, w-4, hint, bright)
	}
}
