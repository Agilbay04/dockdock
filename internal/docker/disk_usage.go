package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"dockdock/internal/safetext"
)

// DiskUsageSection is an internal Detail request, never a sixth sidebar section.
const DiskUsageSection Section = -1

func (d Docker) diskUsage(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, err := d.run(ctx, "system", "df", "--format", "{{json .}}")
	if err != nil {
		return "", err
	}
	if len(data) > OutputLimit {
		return "", ErrOutputLimit
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var lines []string
	for {
		var row map[string]json.RawMessage
		err := dec.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("invalid Docker disk usage JSON")
		}
		values := make(map[string]string)
		for _, field := range []string{"Type", "TotalCount", "Active", "Size", "Reclaimable"} {
			value, ok := row[field]
			var text string
			if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) || json.Unmarshal(value, &text) != nil || strings.TrimSpace(text) == "" {
				return "", fmt.Errorf("invalid Docker disk usage JSON: %s must be a nonempty string", field)
			}
			values[field] = safetext.OneLine(text)
		}
		lines = append(lines, values["Type"], "  Total: "+values["TotalCount"]+" · Active: "+values["Active"], "  Size: "+values["Size"], "  Reclaimable: "+values["Reclaimable"], "")
	}
	if len(lines) == 0 {
		return "No Docker disk usage data returned.", nil
	}
	return strings.Join(lines, "\n") + "Read-only snapshot · Docker-reported sizes; not host disk capacity.\nNo prune or cleanup is performed.", nil
}
