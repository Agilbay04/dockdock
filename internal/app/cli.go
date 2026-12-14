package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"dockdock/internal/buildinfo"
	"dockdock/internal/docker"
	"dockdock/internal/safetext"
	"dockdock/internal/tui"

	tea "charm.land/bubbletea/v2"
)

// Version is shared with the terminal UI and local release tooling.
const Version = buildinfo.Version

// OpenDocker constructs the CLI backend; endpoint and process policy live in docker.
func OpenDocker(ctx context.Context, explicit string) (docker.Docker, error) {
	return docker.OpenDocker(ctx, explicit)
}

type Snapshot struct {
	Product   string            `json:"product"`
	Version   string            `json:"version"`
	Context   string            `json:"context"`
	Section   string            `json:"section"`
	Resources []docker.Resource `json:"resources"`
}

type DockerFactory func(context.Context, string) (docker.Docker, error)

func RunCLI(ctx context.Context, args []string, out, stderr io.Writer, terminal bool, factory DockerFactory) int {
	fs := flag.NewFlagSet("dockdock", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var explicit, snapshot string
	var version, about, check, help bool
	var refreshInterval time.Duration
	fs.DurationVar(&refreshInterval, "refresh-interval", 0, "TUI auto-refresh interval: 0 disables; minimum 1s; default local 3s, SSH 10s")
	fs.StringVar(&explicit, "context", "", "pin a Docker context (overrides Docker environment)")
	fs.StringVar(&snapshot, "snapshot", "", "read-only JSON: --snapshot [containers|images|volumes|networks|compose]")
	fs.BoolVar(&check, "check", false, "read-only Docker daemon readiness check")
	fs.BoolVar(&version, "version", false, "print version")
	fs.BoolVar(&about, "about", false, "print ASCII logo and version (no Docker required)")
	fs.BoolVar(&help, "help", false, "print help")
	fs.Usage = func() {
		fmt.Fprintln(out, "dockdock — mouse-enabled Docker and Compose dashboard\nUsage: dockdock [--context NAME] [--help|--version|--about|--check|--snapshot [SECTION]]")
		fs.SetOutput(out)
		fs.PrintDefaults()
		fs.SetOutput(stderr)
	}
	normalized := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--snapshot" || arg == "-snapshot" {
			value := "containers"
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				value = args[i]
			}
			arg = "--snapshot=" + value
		}
		normalized = append(normalized, arg)
	}
	if err := fs.Parse(normalized); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	refreshExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "refresh-interval" {
			refreshExplicit = true
		}
	})
	if refreshInterval < 0 || (refreshInterval > 0 && refreshInterval < time.Second) {
		fmt.Fprintln(stderr, "--refresh-interval must be 0 (manual only) or at least 1s")
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "Unexpected arguments; use --help")
		return 2
	}
	if help {
		fs.Usage()
		return 0
	}
	if about {
		fmt.Fprint(out, buildinfo.Banner())
		return 0
	}
	if version {
		if terminal {
			fmt.Fprint(out, buildinfo.Banner())
		} else {
			fmt.Fprintln(out, "dockdock "+buildinfo.DisplayVersion)
		}
		return 0
	}
	if check && snapshot != "" {
		fmt.Fprintln(stderr, "Use either --check or --snapshot")
		return 2
	}
	section := docker.Containers
	if snapshot != "" {
		var err error
		section, err = docker.ParseSection(snapshot)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if !terminal && !check && snapshot == "" {
		fmt.Fprintln(stderr, "Interactive dockdock requires a terminal on stdin and stdout; use --check or --snapshot for non-interactive verification.")
		return 1
	}
	d, err := factory(ctx, explicit)
	if err != nil {
		fmt.Fprintln(stderr, docker.CleanError(err.Error()))
		return 1
	}
	if check {
		if err = d.Check(ctx); err != nil {
			fmt.Fprintln(stderr, docker.CleanError(err.Error()))
			return 1
		}
		fmt.Fprintln(out, "Docker ready · context: "+d.Endpoint.Banner())
		return 0
	}
	if snapshot != "" {
		rows, err := d.List(ctx, section)
		if err != nil {
			fmt.Fprintln(stderr, docker.CleanError(err.Error()))
			return 1
		}
		for i := range rows {
			r := &rows[i]
			r.Name = safetext.OneLine(r.Name)
			r.Summary = safetext.OneLine(r.Summary)
			r.State = safetext.OneLine(r.State)
			r.ID = safetext.OneLine(r.ID)
			r.Key = safetext.OneLine(r.Key)
			r.Target = safetext.OneLine(r.Target)
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err = enc.Encode(Snapshot{Product: "dockdock", Version: buildinfo.Version, Context: d.Endpoint.Banner(), Section: section.String(), Resources: rows}); err != nil {
			fmt.Fprintln(stderr, docker.CleanError(err.Error()))
			return 1
		}
		return 0
	}
	m := tui.NewModel(ctx, d, d.Endpoint.Banner(), d.Endpoint.Identity())
	if refreshExplicit {
		m.SetRefreshInterval(refreshInterval)
	}
	defer m.Close()
	_, err = tea.NewProgram(m, tea.WithContext(ctx), tea.WithOutput(out)).Run()
	if err != nil {
		fmt.Fprintln(stderr, docker.CleanError(err.Error()))
		return 1
	}
	return 0
}
