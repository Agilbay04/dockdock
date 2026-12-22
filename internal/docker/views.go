package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"dockdock/internal/safetext"
)

var detailFields = map[Section][]string{
	Containers: {"ID", "Name", "Image", "Status", "ExitCode", "Created"},
	Images:     {"ID", "Tags", "Created", "Architecture", "OS", "Size"},
	Volumes:    {"Name", "Driver", "Scope", "Mountpoint"},
	Networks:   {"ID", "Name", "Driver", "Scope", "Internal", "Attachable"},
}

var detailFormats = map[Section]string{
	Containers: `{"ID":{{json .Id}},"Name":{{json .Name}},"Image":{{json .Config.Image}},"Status":{{json .State.Status}},"ExitCode":{{json .State.ExitCode}},"Created":{{json .Created}}}`,
	Images:     `{"ID":{{json .Id}},"Tags":{{json .RepoTags}},"Created":{{json .Created}},"Architecture":{{json .Architecture}},"OS":{{json .Os}},"Size":{{json .Size}}}`,
	Volumes:    `{"Name":{{json .Name}},"Driver":{{json .Driver}},"Scope":{{json .Scope}},"Mountpoint":{{json .Mountpoint}}}`,
	Networks:   `{"ID":{{json .Id}},"Name":{{json .Name}},"Driver":{{json .Driver}},"Scope":{{json .Scope}},"Internal":{{json .Internal}},"Attachable":{{json .Attachable}}}`,
}

func whitelistJSON(data []byte, keys []string) (string, error) {
	if len(data) > OutputLimit {
		return "", ErrOutputLimit
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", fmt.Errorf("invalid Docker detail JSON: %w", err)
	}
	var lines []string
	for _, k := range keys {
		v, ok := raw[k]
		if !ok {
			continue
		}
		var scalar any
		if err := json.Unmarshal(v, &scalar); err != nil {
			return "", err
		}
		switch x := scalar.(type) {
		case string:
			lines = append(lines, k+": "+safetext.Safe(x))
		case float64, bool:
			lines = append(lines, fmt.Sprintf("%s: %v", k, x))
		case []any:
			var a []string
			for _, value := range x {
				if s, ok := value.(string); ok {
					a = append(a, safetext.Safe(s))
				}
			}
			lines = append(lines, k+": "+strings.Join(a, ", "))
		}
	}
	return strings.Join(lines, "\n"), nil
}

func (d Docker) Detail(ctx context.Context, r Resource) (string, error) {
	if r.Kind == DiskUsageSection {
		return d.diskUsage(ctx)
	}
	if r.Kind == Compose {
		if r.Project == nil {
			return "", fmt.Errorf("missing Compose metadata")
		}
		p := r.Project
		if p.SourceScope == ComposeSourceServer {
			return safetext.Safe("Project: " + p.Name + "\nServer directory: " + p.Directory + "\nFiles: " + strings.Join(p.Files, ", ") + "\nExplicit SSH association: true\n" + r.Summary), nil
		}
		return safetext.Safe("Project: " + p.Name + "\nLocal directory: " + p.Directory + "\nFiles: " + strings.Join(p.Files, ", ") + fmt.Sprintf("\nExplicit local association: %v", p.Registered) + "\n" + r.Summary), nil
	}
	if _, production := d.Exec.(Process); production {
		a, release, err := d.sdkClient()
		if err != nil {
			return "", err
		}
		defer release()
		return a.detail(ctx, r)
	}
	format, ok := detailFormats[r.Kind]
	if !ok {
		return "", fmt.Errorf("invalid resource")
	}
	b, err := d.run(ctx, r.Kind.Command(), "inspect", "--format", format, "--", r.Target)
	if err != nil {
		return "", err
	}
	text, err := whitelistJSON(b, detailFields[r.Kind])
	if err != nil {
		return "", err
	}
	if r.Kind == Containers {
		text += "\nHealth: " + HealthEnum(r.Health) + "\nPorts: " + PortsText(r)
	}
	if r.Kind == Images {
		text += "\nUsage: " + UsageText(r)
		for _, c := range r.Usage.Containers {
			text += "\nContainer: " + c.Name + " · " + c.State + " · " + c.ID
		}
	}
	if r.MetadataError != "" {
		text += "\n" + r.MetadataError
	}
	return safetext.Safe(text), nil
}

func (d Docker) Logs(ctx context.Context, r Resource) (string, error) {
	if r.Kind != Containers {
		return "", fmt.Errorf("logs are only available for containers")
	}
	if _, production := d.Exec.(Process); production {
		a, release, err := d.sdkClient()
		if err != nil {
			return "", err
		}
		defer release()
		return a.logs(ctx, r)
	}
	// Process recognizes the narrow optional boundary to cap and merge both log streams.
	var b []byte
	var err error
	if limited, ok := d.Exec.(interface {
		RunBounded(context.Context, int, bool, ...string) ([]byte, error)
	}); ok {
		if err = d.verify(ctx); err != nil {
			return "", err
		}
		b, err = limited.RunBounded(ctx, LogLimit, true, append(d.Endpoint.Args(), "container", "logs", "--tail", "200", "--timestamps", "--", r.Target)...)
	} else {
		b, err = d.run(ctx, "container", "logs", "--tail", "200", "--timestamps", "--", r.Target)
	}
	if err != nil {
		return "", err
	}
	if len(b) > LogLimit {
		return "", ErrOutputLimit
	}
	lines := strings.Split(strings.TrimSuffix(safetext.Safe(string(b)), "\n"), "\n")
	if len(lines) > 200 {
		lines = lines[len(lines)-200:]
	}
	return strings.Join(lines, "\n"), nil
}

func (d Docker) Stats(ctx context.Context, r Resource) (string, error) {
	if r.Kind != Containers {
		return "", fmt.Errorf("stats are only available for containers")
	}
	if _, production := d.Exec.(Process); production {
		a, release, err := d.sdkClient()
		if err != nil {
			return "", err
		}
		defer release()
		return a.stats(ctx, r)
	}
	b, err := d.run(ctx, "container", "stats", "--no-stream", "--format", "{{json .}}", "--", r.Target)
	if err != nil {
		return "", err
	}
	return whitelistJSON(b, []string{"CPUPerc", "MemUsage", "MemPerc", "NetIO", "BlockIO", "PIDs"})
}
