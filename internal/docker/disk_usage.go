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
	"github.com/docker/go-units"
)

// DiskUsageSection is an internal Detail request, never a sixth sidebar section.
const DiskUsageSection Section = -1

func (d Docker) diskUsage(ctx context.Context) (string, error) {
	if _, production := d.Exec.(Process); production {
		a, release, err := d.sdkClient()
		if err != nil {
			return "", err
		}
		out, err := a.diskUsage(ctx)
		release()
		if err != nil || !strings.Contains(out, "Build Cache\n  Unknown") {
			return out, err
		}
		if err := d.verify(ctx); err != nil {
			return out, nil
		}
		if _, ok := d.Exec.(budgetCommandRunner); ok {
			cacheCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			if data, cacheErr := readBuildxCacheData(cacheCtx, d.Exec, d.Endpoint); cacheErr == nil {
				if summary, summaryErr := buildxCacheSummary(out, data); summaryErr == nil {
					out = summary
				}
			}
		}
		return out, nil
	}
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
	return strings.Join(lines, "\n") + "Read-only snapshot · Docker/Buildx-reported sizes; not host disk capacity.\nRefresh is read-only; default dangling Buildx cache pruning is a separate confirmed action.", nil
}

type buildxCacheUsage struct {
	TotalCount  int64
	ActiveCount int64
	TotalSize   int64
	Reclaimable int64
}

type budgetCommandRunner interface {
	RunWithBudget(context.Context, time.Duration, int, bool, ...string) ([]byte, error)
}

func readBuildxCacheData(ctx context.Context, executor Executor, endpoint Endpoint) ([]byte, error) {
	builder, err := resolveBuildxBuilder(ctx, executor, endpoint)
	if err != nil {
		return nil, err
	}
	args := append(endpoint.Args(), "buildx", "du", "--builder="+builder, "--format=json")
	return runBoundedBuildx(ctx, executor, args...)
}

func runBoundedBuildx(ctx context.Context, executor Executor, args ...string) ([]byte, error) {
	if runner, ok := executor.(budgetCommandRunner); ok {
		return runner.RunWithBudget(ctx, 20*time.Second, OutputLimit, false, args...)
	}
	bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return executor.Run(bounded, args...)
}

func resolveBuildxBuilder(ctx context.Context, executor Executor, endpoint Endpoint) (string, error) {
	args := append(endpoint.Args(), "buildx", "inspect")
	out, err := runBoundedBuildx(ctx, executor, args...)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		field, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(field) != "Name" {
			continue
		}
		builder := strings.TrimSpace(value)
		if len(builder) == 0 || len(builder) > 255 || atom(builder, "Buildx builder name") != nil {
			return "", fmt.Errorf("invalid selected Buildx builder name")
		}
		return builder, nil
	}
	return "", fmt.Errorf("selected Buildx builder name unavailable")
}

func readBuildxCacheUsage(ctx context.Context, executor Executor, endpoint Endpoint) (buildxCacheUsage, error) {
	data, err := readBuildxCacheData(ctx, executor, endpoint)
	if err != nil {
		return buildxCacheUsage{}, err
	}
	return parseBuildxCacheUsage(data)
}

func buildxCacheSummary(engineSummary string, data []byte) (string, error) {
	usage, err := parseBuildxCacheUsage(data)
	if err != nil {
		return "", err
	}
	const unknown = "Build Cache\n  Unknown (not reported by Docker)\n\n"
	if !strings.Contains(engineSummary, unknown) {
		return "", fmt.Errorf("Engine disk usage did not mark Build Cache unknown")
	}
	return strings.Replace(engineSummary, unknown, renderBuildxCacheUsage(usage), 1), nil
}

func parseBuildxCacheUsage(data []byte) (buildxCacheUsage, error) {
	if len(data) > OutputLimit {
		return buildxCacheUsage{}, ErrOutputLimit
	}
	var result buildxCacheUsage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	for {
		var row map[string]json.RawMessage
		err := dec.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil || row == nil {
			return buildxCacheUsage{}, fmt.Errorf("invalid Buildx disk usage JSON")
		}
		var id string
		if json.Unmarshal(row["ID"], &id) != nil || strings.TrimSpace(id) == "" {
			return buildxCacheUsage{}, fmt.Errorf("invalid Buildx disk usage record identity")
		}
		var size int64
		if raw := row["Size"]; len(raw) == 0 || string(raw) == "null" {
			return buildxCacheUsage{}, fmt.Errorf("invalid Buildx disk usage record size")
		} else if json.Unmarshal(raw, &size) != nil {
			var human string
			if json.Unmarshal(raw, &human) != nil {
				return buildxCacheUsage{}, fmt.Errorf("invalid Buildx disk usage record size")
			}
			size, err = units.FromHumanSize(human)
			if err != nil {
				return buildxCacheUsage{}, fmt.Errorf("invalid Buildx disk usage record size")
			}
		}
		if size < 0 || result.TotalSize > int64(^uint64(0)>>1)-size {
			return buildxCacheUsage{}, fmt.Errorf("invalid Buildx disk usage total")
		}
		var reclaimable bool
		if raw := row["Reclaimable"]; len(raw) == 0 ||
			bytes.Equal(bytes.TrimSpace(raw), []byte("null")) ||
			json.Unmarshal(raw, &reclaimable) != nil {
			return buildxCacheUsage{}, fmt.Errorf("invalid Buildx disk usage reclaimable state")
		}
		result.TotalCount++
		result.TotalSize += size
		if reclaimable {
			result.Reclaimable += size
		} else {
			result.ActiveCount++
		}
	}
	return result, nil
}

func renderBuildxCacheUsage(u buildxCacheUsage) string {
	pct := int64(0)
	if u.TotalSize > 0 {
		pct = int64(float64(u.Reclaimable) / float64(u.TotalSize) * 100)
	}
	return fmt.Sprintf("Build Cache\n  Total: %d · Active: %d\n  Size: %s\n  Reclaimable: %s (%d%%)\n\n", u.TotalCount, u.ActiveCount, units.HumanSize(float64(u.TotalSize)), units.HumanSize(float64(u.Reclaimable)), pct)
}
