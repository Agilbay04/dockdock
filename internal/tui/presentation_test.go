package tui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"dockdock/internal/docker"
	"github.com/charmbracelet/x/ansi"
)

func presentationModel(r docker.Resource, width, height int) *Model {
	m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
	m.width, m.height, m.section = width, height, r.Kind
	m.rows[r.Kind] = []docker.Resource{r}
	return m
}

func TestSelectedKindLabelsAndShortIdentity(t *testing.T) {
	id := strings.Repeat("abcdef01", 8)
	for _, tc := range []struct {
		r     docker.Resource
		wants []string
	}{
		{docker.Resource{Kind: docker.Images, Key: id, ID: "sha256:" + id, Target: "example.test/demo:latest", Name: "example.test/demo:latest", Summary: "42 MB", Usage: docker.ImageUsage{Known: true}}, []string{"Reference:", "ID: abcdef01abcd", "Size: 42 MB", "Usage: Unused"}},
		{docker.Resource{Kind: docker.Volumes, Key: "demo-data", ID: "demo-data", Target: "demo-data", Name: "demo-data", Summary: "local"}, []string{"Name: demo-data", "Driver: local"}},
		{docker.Resource{Kind: docker.Networks, Key: id, ID: id, Target: id, Name: "demo-net", Summary: "bridge · local"}, []string{"Driver: bridge", "Scope: local"}},
		{docker.Resource{Kind: docker.Compose, Key: "demo", ID: "demo", Target: "demo", Name: "demo", State: "running(1)", Summary: "registered · /srv/demo", Project: &docker.ComposeProject{Name: "demo", Directory: "/srv/demo", Files: []string{"compose.yaml", "extra,dev.yaml"}, Registered: true}}, []string{"Project: demo", "Source: Registered", "State: running(1)", "Directory: /srv/demo", "Files: 2"}},
	} {
		m := presentationModel(tc.r, 160, 42)
		text := ansi.Strip(m.View().Content)
		for _, want := range tc.wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", tc.r.Kind, want)
			}
		}
		if strings.Contains(text, "State: \n") || strings.Contains(text, id[12:36]) {
			t.Errorf("empty state or long wrapped hash: %s", text)
		}
	}
	m := presentationModel(docker.Resource{Kind: docker.Images}, 112, 30)
	m.rows[docker.Images] = nil
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "No resource selected") {
		t.Fatal(text)
	}
}
func TestContainerPortPresentationCountsAndBoundedEntries(t *testing.T) {
	r := docker.Resource{Kind: docker.Containers, Key: "demo", ID: strings.Repeat("a", 64), Target: "demo", Name: "demo", State: "running", Health: "healthy", PortsKnown: true,
		Ports: []docker.Port{
			{HostIP: "127.0.0.1", HostPort: "8080", ContainerPort: "80", Protocol: "tcp"},
			{HostIP: "0.0.0.0", HostPort: "8081", ContainerPort: "80", Protocol: "tcp"},
			{HostIP: "2001:db8::1234", HostPort: "8082", ContainerPort: "80", Protocol: "tcp"},
			{ContainerPort: "90", Protocol: "udp"},
		}}
	m := presentationModel(r, 160, 42)
	text := ansi.Strip(m.View().Content)
	for _, want := range []string{"Ports: 3 published / 1 exposed", "127.0.0.1:8080→80/tcp", "0.0.0.0:8081→80/tcp", "[2001:db8::1234]:8082→80/tcp", "90/udp (exposed)", "↵ Inspect"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	// The list's secondary row contains counts, never the address list.
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "Health: healthy") {
			table := []rune(line)[:110]
			if strings.Contains(string(table), "8080") || !strings.Contains(string(table), "3 published") {
				t.Fatalf("dense secondary row: %s", line)
			}
		}
	}
	for i := 0; i < 30; i++ {
		r.Ports = append(r.Ports, docker.Port{HostIP: "127.0.0.1", HostPort: "9000", ContainerPort: "90", Protocol: "tcp"})
	}
	m = presentationModel(r, 112, 30)
	text = ansi.Strip(m.View().Content)
	if !strings.Contains(text, "more · Inspect") || !strings.Contains(text, "↵ Inspect") {
		t.Fatal("overflow/hint lost", text)
	}
	for _, tc := range []struct {
		known bool
		want  string
	}{{false, "Ports: Unknown"}, {true, "Ports: None"}} {
		r.PortsKnown, r.Ports = tc.known, nil
		m = presentationModel(r, 160, 42)
		if !strings.Contains(ansi.Strip(m.View().Content), tc.want) {
			t.Fatal(tc.want)
		}
	}
}

type presentationBackend struct {
	fakeBackend
	detail, stats, logs string
	err                 error
}

func (b *presentationBackend) Detail(context.Context, docker.Resource) (string, error) {
	return b.detail, b.err
}
func (b *presentationBackend) Stats(context.Context, docker.Resource) (string, error) {
	return b.stats, b.err
}
func (b *presentationBackend) Logs(context.Context, docker.Resource) (string, error) {
	return b.logs, b.err
}

func TestInspectTypedEntriesPreserveFullDataAndCommaPaths(t *testing.T) {
	id := strings.Repeat("01234567", 8)
	cases := []struct {
		r      docker.Resource
		detail string
		wants  []string
	}{
		{docker.Resource{Kind: docker.Containers, Key: id, ID: id, Target: id, Name: "demo", PortsKnown: true, Ports: []docker.Port{{HostIP: "127.0.0.1", HostPort: "8080", ContainerPort: "80", Protocol: "tcp"}, {HostIP: "::", HostPort: "8080", ContainerPort: "80", Protocol: "tcp"}}}, "ID: " + id + "\nName: demo\nImage: example.test/demo:latest\nStatus: running\nExitCode: 0\nCreated: yesterday\nHealth: healthy\nPorts: 127.0.0.1:8080→80/tcp, [::]:8080→80/tcp", []string{"CONTAINER DETAILS", "  ID: " + id, "  Exit code: 0", "PORTS\n  127.0.0.1:8080→80/tcp\n  [::]:8080→80/tcp"}},
		{docker.Resource{Kind: docker.Compose, Key: "demo", ID: "demo", Target: "demo", Name: "demo", Project: &docker.ComposeProject{Name: "demo", Directory: "/srv/demo", Files: []string{"/srv/demo/one,two.yaml", "/srv/demo/extra.yaml"}, Registered: true}}, "Project: demo\nLocal directory: /srv/demo\nFiles: /srv/demo/one,two.yaml, /srv/demo/extra.yaml\nExplicit local association: true\nregistered · /srv/demo", []string{"COMPOSE DETAILS", "  Local directory: /srv/demo", "FILES\n  /srv/demo/one,two.yaml\n  /srv/demo/extra.yaml", "  Explicit local association: true", "  registered · /srv/demo"}},
		{docker.Resource{Kind: docker.Images, Key: id, ID: id, Target: "demo:latest", Name: "demo:latest", Usage: docker.ImageUsage{Known: true, Containers: []docker.ContainerRef{{Name: "demo-worker", State: "exited", ID: id}}}}, "ID: " + id + "\nSize: 100\nTags: demo:latest, demo:stable\nUsage: Used (1)\nContainer: demo-worker · exited · " + id, []string{"IMAGE DETAILS", "  Tags: demo:latest, demo:stable", "USAGE\n  Used (1)\n  demo-worker · exited · " + id}},
	}
	for _, tc := range cases {
		m := presentationModel(tc.r, 112, 30)
		m.backend = &presentationBackend{detail: tc.detail}
		cmd := m.openPane("detail")
		if cmd == nil {
			t.Fatal("no detail command")
		}
		msg := cmd().(paneMsg)
		for _, want := range tc.wants {
			if !strings.Contains(msg.content, want) {
				t.Errorf("%s missing %q in %q", tc.r.Kind, want, msg.content)
			}
		}
		if strings.Contains(msg.content, "Env:") || strings.Contains(msg.content, "Labels:") {
			t.Fatal("non-whitelisted output")
		}
		m.Update(msg)
		m.paneKey("end")
		if m.pane.offset != max(0, len(m.paneLines())-m.paneCapacity()) {
			t.Fatal("End geometry")
		}
	}
}

func TestStatsLabelsAndRawOutputsNotInterpreted(t *testing.T) {
	r := fixtureRows()[0]
	r.State = "running"
	m := presentationModel(r, 112, 30)
	b := &presentationBackend{stats: "CPUPerc: 1%\nMemUsage: 1MiB / 1GiB\nMemPerc: 0.1%\nNetIO: 0B / 1B\nBlockIO: 0B / 0B\nPIDs: 2", logs: "CPUPerc: raw, log\nPorts: literal"}
	m.backend = b
	msg := m.openPane("stats")().(paneMsg)
	for _, want := range []string{"CONTAINER STATS", "  CPU: 1%", "  Memory usage: 1MiB / 1GiB", "  Memory: 0.1%", "  Network I/O: 0B / 1B", "  Block I/O: 0B / 0B", "  Processes: 2"} {
		if !strings.Contains(msg.content, want) {
			t.Errorf("missing %q", want)
		}
	}
	msg = m.openPane("logs")().(paneMsg)
	if msg.content != b.logs {
		t.Fatal("logs reformatted")
	}
	b.err = fmt.Errorf("CPUPerc: failure")
	msg = m.openPane("stats")().(paneMsg)
	if msg.content != b.stats || msg.err == nil {
		t.Fatal("error formatted as schema")
	}
}

func TestSelectedImageUsageIsExplicitAndNamesLimited(t *testing.T) {
	r := docker.Resource{Kind: docker.Images, Key: "demo", ID: strings.Repeat("b", 64), Target: "demo:latest", Name: "demo:latest"}
	for i := 0; i < 8; i++ {
		r.Usage.Containers = append(r.Usage.Containers, docker.ContainerRef{Name: fmt.Sprintf("worker-%d", i), ID: strings.Repeat("c", 64), State: "exited"})
	}
	r.Usage.Known = true
	m := presentationModel(r, 160, 42)
	text := ansi.Strip(m.View().Content)
	for _, want := range []string{"Size: Unknown", "Usage: Used (8)", "worker-0", "worker-2", "+5 more · Inspect"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(text, "worker-3") {
		t.Fatal("unbounded selected user list")
	}
	r.Usage.Known = false
	m = presentationModel(r, 160, 42)
	if !strings.Contains(ansi.Strip(m.View().Content), "Usage: Unknown") {
		t.Fatal("unknown usage inferred")
	}
}

func TestPresentationSmallLayoutKeepsSelectionHintAndBoundTargets(t *testing.T) {
	r := fixtureRows()[0]
	r.ID = strings.Repeat("b", 64)
	r.Target = r.ID
	for _, width := range []int{76, 112, 144, 160, 200} {
		for _, height := range []int{22, 30, 42} {
			m := presentationModel(r, width, height)
			text := ansi.Strip(m.View().Content)
			lines := strings.Split(text, "\n")
			if len(lines) != height {
				t.Fatalf("%dx%d height=%d", width, height, len(lines))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) != width {
					t.Fatalf("%dx%d overdraw", width, height)
				}
			}
			if !strings.Contains(text, "Inspect") {
				t.Fatal("lost Inspect navigation")
			}
			// Short-height Selected must be useful, not a truncated stack of fields.
			if height == 22 {
				if !strings.Contains(text, "demo-web · exited") {
					t.Errorf("%dx%d missing compact state", width, height)
				}
			}
			v := m.View()
			if v.OnMouse == nil {
				t.Fatal("mouse disabled")
			}
			// Inspect's rendered hit stays bound to the full resource, not short ID.
			// Existing mouse regressions cover stale rows and action authorization.
			if m.current().Target != r.Target || m.current().ID != r.ID {
				t.Fatal("identity changed")
			}
		}
	}
}

func TestResourceTableUsesKindCorrectColumnLabels(t *testing.T) {
	for _, tc := range []struct {
		kind   docker.Section
		header string
	}{{docker.Images, "SIZE"}, {docker.Volumes, "DRIVER"}, {docker.Networks, "DRIVER / SCOPE"}, {docker.Compose, "STATE / SOURCE"}} {
		r := docker.Resource{Kind: tc.kind, Key: "demo", ID: "demo", Target: "demo", Name: "demo", Summary: "registered · /srv/demo", Project: &docker.ComposeProject{Registered: true}}
		m := presentationModel(r, 160, 42)
		line := strings.Split(ansi.Strip(m.View().Content), "\n")[10]
		if !strings.Contains(line, tc.header) || strings.Contains(line, "STATE / SIZE") {
			t.Errorf("%s column: %s", tc.kind, line)
		}
		if tc.kind == docker.Compose {
			line = strings.Split(ansi.Strip(m.View().Content), "\n")[12]
			if strings.Contains(string([]rune(line)[:110]), "registered ·") {
				t.Fatal("directory merged into state")
			}
		}
	}
}

func TestInspectWrappedValuesKeepContinuationIndent(t *testing.T) {
	r := fixtureRows()[0]
	m := presentationModel(r, 76, 22)
	m.backend = &presentationBackend{detail: "ID: " + strings.Repeat("a", 64) + "\nImage: " + strings.Repeat("image-", 40)}
	m.Update(m.openPane("detail")())
	lines := m.paneLines()
	for i, line := range lines {
		if strings.TrimSpace(line) == "" || i == 0 {
			continue
		}
		if !strings.HasPrefix(line, "  ") {
			t.Fatalf("value continuation looks like heading: %q", line)
		}
		if ansi.StringWidth(line) > 64 {
			t.Fatal("wrapping crossed gutter")
		}
	}
}

func TestNarrowContainerSecondaryKeepsBothBindingCounts(t *testing.T) {
	r := fixtureRows()[0]
	r.Health = "no-healthcheck"
	r.PortsKnown = true
	r.Ports = []docker.Port{{HostPort: "8080", HostIP: "127.0.0.1", ContainerPort: "80", Protocol: "tcp"}, {ContainerPort: "90", Protocol: "tcp"}}
	for _, width := range []int{76, 112} {
		m := presentationModel(r, width, 30)
		row := strings.Split(ansi.Strip(m.View().Content), "\n")[13]
		if !strings.Contains(row, "no-healthcheck") || !strings.Contains(row, "1 published / 1 exposed") {
			t.Fatalf("%d loses counts: %s", width, row)
		}
	}
}

func TestAdaptiveSelectedGeometryAndRenderedToolbarIdentity(t *testing.T) {
	r := fixtureRows()[0]
	r.ID = strings.Repeat("d", 64)
	r.Target = r.ID
	previous := 0
	for _, width := range []int{112, 144, 160, 200} {
		m := presentationModel(r, width, 42)
		row := strings.Split(ansi.Strip(m.View().Content), "\n")[9]
		at := strings.LastIndex(row, "╭")
		selectedWidth := width - 1 - ansi.StringWidth(row[:at])
		if selectedWidth < 32 || selectedWidth > 52 || selectedWidth <= previous && width < 200 {
			t.Fatalf("adaptive width %d -> %d", width, selectedWidth)
		}
		previous = selectedWidth
		click := renderedClick(t, m.View(), "[ Inspect ]")().(clickMsg)
		if click.hit.resource.ID != r.ID || click.hit.resource.Target != r.Target {
			t.Fatal("Inspect hit shortened identity")
		}
		cmd := m.mouseClick(click.hit)
		if cmd == nil || m.pane.resource.ID != r.ID {
			t.Fatal("Inspect target lost")
		}
		m.closePane()
		click = renderedClick(t, m.View(), "[ Start ]")().(clickMsg)
		if click.hit.resource.ID != r.ID || click.hit.resource.Target != r.Target {
			t.Fatal("action hit shortened identity")
		}
		m.mouseClick(click.hit)
		if m.pending == nil || m.pending.Resource.ID != r.ID || m.pending.Resource.Target != r.Target {
			t.Fatal("action confirmation not bound")
		}
	}
}

func TestTypedInspectEndAndScrollbarExposeFinalPath(t *testing.T) {
	r := docker.Resource{Kind: docker.Compose, Key: "demo", Name: "demo", ID: "demo", Target: "demo", Project: &docker.ComposeProject{Name: "demo", Directory: "/srv/demo"}}
	for i := 0; i < 24; i++ {
		r.Project.Files = append(r.Project.Files, fmt.Sprintf("/srv/demo/part,%02d.yaml", i))
	}
	for _, width := range []int{76, 112, 144, 160, 200} {
		m := presentationModel(r, width, 22)
		m.backend = &presentationBackend{detail: "Project: demo\nLocal directory: /srv/demo\nFiles: " + strings.Join(r.Project.Files, ", ")}
		m.Update(m.openPane("detail")())
		m.paneKey("pgdown")
		if m.pane.offset != m.paneCapacity() {
			t.Fatal("PageDown differs from drawing geometry")
		}
		m.paneKey("end")
		text := ansi.Strip(m.View().Content)
		for _, want := range []string{"/srv/demo/part,23.yaml", "[ Close ]", "Scroll ↑↓"} {
			if !strings.Contains(text, want) {
				t.Fatalf("width %d End hides %q", width, want)
			}
		}
		track := scrollbarCells(t, m)
		if !strings.HasSuffix(track, "█") {
			t.Fatal("End thumb not at bottom")
		}
		m.Update(renderedClick(t, m.View(), "[ Close ]")())
		if m.pane.mode != "" {
			t.Fatal("Close not clickable")
		}
	}
}

func TestInspectUnknownTextAndCommaScalarsRemainIntact(t *testing.T) {
	r := docker.Resource{Kind: docker.Containers, PortsKnown: true}
	text := "ID: full-id\nName: comma, name\nPorts: future-format, do-not-split\nUnknown: a,b\ncontinued value"
	got := detailPresentation(r, text, false)
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(got, "  "+line) {
			t.Fatalf("lost scalar/fallback line %q", line)
		}
	}
	got = detailPresentation(r, "Name: demo\x1b[31m\u202e\nPorts: None", false)
	if strings.ContainsAny(got, "\x1b\u202e") {
		t.Fatal("terminal controls survived")
	}
}

func TestInspectFallbackFormattingAllocationBound(t *testing.T) {
	r := docker.Resource{Kind: docker.Images, Usage: docker.ImageUsage{Known: true}}
	for i := 0; i < 128; i++ {
		r.Usage.Containers = append(r.Usage.Containers, docker.ContainerRef{Name: fmt.Sprintf("worker-%d", i), State: "exited", ID: strings.Repeat("e", 64)})
	}
	// Future/mismatched whitelisted text must not repeatedly sanitize the entire
	// typed usage array once for every input line.
	text := strings.Repeat("Name: demo\n", 2000)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got := detailPresentation(r, text, false)
	runtime.ReadMemStats(&after)
	if got == "" {
		t.Fatal("missing fallback")
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 4<<20 {
		t.Fatalf("fallback formatting allocated %d bytes; budget %d", n, 4<<20)
	}
}

func TestSelectedPreservesHexResourceNamesInFullAndCompactLayouts(t *testing.T) {
	const name = "abcdef1234567890"
	for _, kind := range []docker.Section{docker.Containers, docker.Compose, docker.Volumes, docker.Networks, docker.Images} {
		r := docker.Resource{Kind: kind, Key: "demo", Name: name, ID: strings.Repeat("f", 64), Target: "demo", State: "running", Summary: "local"}
		for _, height := range []int{3, 29} {
			c := newCanvas(52, 30)
			drawSelected(c, r, 0, 0, 52, height)
			if text := ansi.Strip(c.render()); !strings.Contains(text, name) {
				t.Errorf("%s height %d shortened ordinary name: %s", kind, height, text)
			}
		}
		label := "Name: "
		if kind == docker.Compose {
			label = "Project: "
		}
		if kind == docker.Images {
			label = "Reference: "
		}
		if fields := strings.Join(selectedFields(r), "\n"); !strings.Contains(fields, label+name) {
			t.Errorf("%s core fields shortened name", kind)
		}
	}
	// Only an explicitly ID-valued image reference may use the short display ID.
	for _, id := range []string{strings.Repeat("a", 64), "sha256:" + strings.Repeat("b", 64)} {
		r := docker.Resource{Kind: docker.Images, Key: id, ID: id, Name: id, Target: id}
		for _, height := range []int{3, 29} {
			c := newCanvas(52, 30)
			drawSelected(c, r, 0, 0, 52, height)
			text := ansi.Strip(c.render())
			if !strings.Contains(text, displayID(id)) || strings.Contains(text, strings.Repeat("a", 20)) || strings.Contains(text, strings.Repeat("b", 20)) {
				t.Fatalf("dangling image reference not abbreviated: %s", text)
			}
		}
	}
}

func TestSelectedShortHeightsNeverEvictCoreFieldsForPorts(t *testing.T) {
	for _, height := range []int{23, 24, 25} {
		for _, metadata := range []string{"", "Container metadata incomplete"} {
			r := docker.Resource{Kind: docker.Containers, Key: "demo", Name: "demo", ID: strings.Repeat("a", 64), Target: "demo", State: "running", Summary: "demo:latest · Up 2 hours", Health: "healthy", PortsKnown: true, MetadataError: metadata, Ports: []docker.Port{{HostIP: "127.0.0.1", HostPort: "8080", ContainerPort: "80", Protocol: "tcp"}}}
			c := newCanvas(48, height-13)
			drawSelected(c, r, 0, 0, 48, height-13)
			text := ansi.Strip(c.render())
			// These nonblank core fields plus a reserved Inspect row fit after removing
			// separators. Optional bindings must never displace any of them.
			for _, want := range selectedFields(r) {
				if want != "" && !strings.Contains(text, want) {
					t.Errorf("height %d metadata %t evicts core %q: %s", height, metadata != "", want, text)
				}
			}
			if !strings.Contains(text, "Inspect") {
				t.Error("lost reserved Inspect affordance")
			}
			if !strings.Contains(text, "127.0.0.1:8080→80/tcp") && !strings.Contains(text, "+1 more · Inspect") {
				t.Errorf("height %d silently hides binding", height)
			}
		}
	}
}

func TestSelectedShortHeightsKeepMetadataAndImageCoreBeforeUserOverflow(t *testing.T) {
	for _, height := range []int{23, 24, 25} {
		for _, metadata := range []string{"", "Image usage incomplete"} {
			r := docker.Resource{Kind: docker.Images, Key: "demo", Name: "demo:latest", ID: strings.Repeat("b", 64), Target: "demo:latest", Summary: "42 MB", MetadataError: metadata, Usage: docker.ImageUsage{Known: true}}
			for i := 0; i < 8; i++ {
				r.Usage.Containers = append(r.Usage.Containers, docker.ContainerRef{Name: fmt.Sprintf("worker-%d", i), State: "exited"})
			}
			c := newCanvas(48, height-13)
			drawSelected(c, r, 0, 0, 48, height-13)
			text := ansi.Strip(c.render())
			for _, want := range selectedFields(r) {
				if want != "" && !strings.Contains(text, want) {
					t.Errorf("height %d metadata %t evicts image core %q: %s", height, metadata != "", want, text)
				}
			}
			if !strings.Contains(text, "more · Inspect") {
				t.Errorf("height %d silently hides image users: %s", height, text)
			}
			if strings.Contains(text, "worker-3") {
				t.Error("consumer list exceeded three-name bound")
			}
		}
	}
}

func TestCompactSelectedKeepsMetadataWarningAndHealthCountsWhenTheyFit(t *testing.T) {
	r := docker.Resource{Kind: docker.Containers, Key: "demo", Name: "demo", ID: strings.Repeat("c", 64), Target: "demo", State: "running", Health: "unhealthy", PortsKnown: true, MetadataError: "Container metadata incomplete"}
	for _, height := range []int{3, 9} {
		c := newCanvas(48, height)
		drawSelected(c, r, 0, 0, 48, height)
		text := ansi.Strip(c.render())
		if !strings.Contains(text, "Metadata") || !strings.Contains(text, "Inspect") || !strings.Contains(text, "demo · running") {
			t.Errorf("compact height %d hides summary, warning or Inspect: %s", height, text)
		}
		if height == 9 {
			for _, want := range []string{"Container metadata incomplete", "Health: unhealthy", "Ports: None"} {
				if !strings.Contains(text, want) {
					t.Errorf("compact has room but hides %q", want)
				}
			}
		}
	}
}

func TestSelectedCoreBudgetInvariantAcrossKinds(t *testing.T) {
	for _, kind := range []docker.Section{docker.Containers, docker.Images, docker.Compose, docker.Volumes, docker.Networks} {
		r := docker.Resource{Kind: kind, Key: "demo", Name: "abcdef1234567890", ID: strings.Repeat("d", 64), Target: "demo", State: "running", Summary: "local", Health: "healthy", PortsKnown: true, MetadataError: "Metadata incomplete"}
		for i := 0; i < 12; i++ {
			r.Ports = append(r.Ports, docker.Port{HostIP: "127.0.0.1", HostPort: fmt.Sprint(8080 + i), ContainerPort: "80", Protocol: "tcp"})
			r.Usage.Containers = append(r.Usage.Containers, docker.ContainerRef{Name: fmt.Sprintf("worker-%d", i), State: "running"})
		}
		var core []string
		for _, line := range selectedFields(r) {
			if line != "" {
				core = append(core, line)
			}
		}
		for capacity := 1; capacity <= 18; capacity++ {
			lines, hint, fits := selectedLines(r, 44, capacity)
			if fits != (len(core) <= capacity) {
				t.Fatalf("%s capacity %d wrong core-fit decision", kind, capacity)
			}
			if !fits {
				continue
			}
			if len(lines) > capacity || !strings.Contains(hint, "Inspect") {
				t.Fatalf("%s capacity %d violated body/hint reservation", kind, capacity)
			}
			for _, field := range core {
				found := false
				for _, line := range lines {
					found = found || line == field
				}
				if !found {
					t.Errorf("%s capacity %d optional entries evicted %q", kind, capacity, field)
				}
			}
		}
	}
}

func TestCompactSelectedUsesSpareRowsForHealthAndCountsWithoutWarning(t *testing.T) {
	r := docker.Resource{Kind: docker.Containers, Key: "demo", Name: "demo", ID: strings.Repeat("c", 64), Target: "demo", State: "running", Health: "healthy", PortsKnown: true}
	c := newCanvas(48, 9)
	drawSelected(c, r, 0, 0, 48, 9)
	text := ansi.Strip(c.render())
	for _, want := range []string{"demo · running", "Health: healthy", "Ports: None", "Inspect"} {
		if !strings.Contains(text, want) {
			t.Errorf("compact spare rows hide %q: %s", want, text)
		}
	}
}
