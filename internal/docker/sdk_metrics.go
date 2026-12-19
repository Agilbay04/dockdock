package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/docker/go-units"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"
)

// diskUsage renders only aggregate values from the daemon's read-only snapshot.
func (s *sdkAdapter) diskUsage(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	capture := &diskUsageCapture{}
	ctx = context.WithValue(ctx, diskUsageCaptureKey{}, capture)
	d, err := s.client.DiskUsage(ctx, client.DiskUsageOptions{Containers: true, Images: true, Volumes: true, BuildCache: true})
	if err != nil {
		return "", err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(capture.body, &raw); err != nil || raw == nil {
		return "", fmt.Errorf("invalid Docker disk usage response")
	}
	legacy := versions.LessThan(s.client.ClientVersion(), "1.52")
	rows := []struct {
		name, modern, alias, legacy  string
		total, active, size, reclaim int64
	}{
		{"Images", "ImageUsage", "ImagesUsage", "Images", d.Images.TotalCount, d.Images.ActiveCount, d.Images.TotalSize, d.Images.Reclaimable},
		{"Containers", "ContainerUsage", "ContainersUsage", "Containers", d.Containers.TotalCount, d.Containers.ActiveCount, d.Containers.TotalSize, d.Containers.Reclaimable},
		{"Local Volumes", "VolumeUsage", "VolumesUsage", "Volumes", d.Volumes.TotalCount, d.Volumes.ActiveCount, d.Volumes.TotalSize, d.Volumes.Reclaimable},
		{"Build Cache", "BuildCacheUsage", "", "BuildCache", d.BuildCache.TotalCount, d.BuildCache.ActiveCount, d.BuildCache.TotalSize, d.BuildCache.Reclaimable},
	}
	var b strings.Builder
	for _, r := range rows {
		known := false
		if legacy {
			var items []json.RawMessage
			v := raw[r.legacy]
			known = len(v) > 0 && string(v) != "null" && json.Unmarshal(v, &items) == nil
			for _, item := range items {
				var fields map[string]json.RawMessage
				if json.Unmarshal(item, &fields) != nil || fields == nil {
					known = false
					continue
				}
				var keys []string
				switch r.legacy {
				case "Images":
					keys = []string{"Containers", "Size", "SharedSize"}
				case "Containers":
					keys = []string{"State", "SizeRw"}
				case "BuildCache":
					keys = []string{"InUse", "Shared", "Size"}
				case "Volumes":
					var usage map[string]json.RawMessage
					if json.Unmarshal(fields["UsageData"], &usage) != nil || usage == nil {
						known = false
					} else {
						fields = usage
						keys = []string{"RefCount", "Size"}
					}
				}
				for _, key := range keys {
					value := fields[key]
					if len(value) == 0 || string(value) == "null" || string(value) == "-1" {
						known = false
					}
				}
			}
			if r.legacy == "Images" {
				known = known && len(raw["LayersSize"]) > 0 && string(raw["LayersSize"]) != "null"
			}
		} else {
			value := raw[r.modern]
			if len(value) == 0 && r.alias != "" {
				value = raw[r.alias]
			}
			var fields map[string]json.RawMessage
			known = json.Unmarshal(value, &fields) == nil && fields != nil
			values := []*int64{&r.total, &r.active, &r.size, &r.reclaim}
			for i, key := range []string{"TotalCount", "ActiveCount", "TotalSize", "Reclaimable"} {
				field := fields[key]
				if !known || len(field) == 0 || string(field) == "null" || json.Unmarshal(field, values[i]) != nil {
					known = false
				}
			}
		}
		if !known {
			fmt.Fprintf(&b, "%s\n  Unknown (not reported by Docker)\n\n", r.name)
			continue
		}
		if r.total < 0 || r.active < 0 || r.size < 0 || r.reclaim < 0 {
			return "", fmt.Errorf("invalid Docker disk usage values")
		}
		pct := int64(0)
		if r.size > 0 {
			pct = int64(float64(r.reclaim) / float64(r.size) * 100)
		}
		fmt.Fprintf(&b, "%s\n  Total: %d · Active: %d\n  Size: %s\n  Reclaimable: %s (%d%%)\n\n", r.name, r.total, r.active, units.HumanSize(float64(r.size)), units.HumanSize(float64(r.reclaim)), pct)
	}
	b.WriteString("Read-only snapshot · Docker/Buildx-reported sizes; not host disk capacity.\nRefresh is read-only; default dangling Buildx cache pruning is a separate confirmed action.")
	return b.String(), nil
}

// stats obtains a non-streaming two-sample snapshot, retaining only displayed metrics.
func (s *sdkAdapter) stats(ctx context.Context, r Resource) (string, error) {
	if r.Kind != Containers {
		return "", fmt.Errorf("stats are only available for containers")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.client.ContainerStats(ctx, r.Target, client.ContainerStatsOptions{IncludePreviousSample: true})
	if err != nil {
		return "", err
	}
	defer result.Body.Close()
	// The finite stats body is bounded by sdkBoundedTransport and the request
	// context. Keep JSON presence separately: the SDK's numeric zero values
	// cannot distinguish an absent measurement from an explicitly reported zero.
	var raw json.RawMessage
	dec := json.NewDecoder(result.Body)
	if err := dec.Decode(&raw); err != nil {
		return "", fmt.Errorf("invalid Docker stats response")
	}
	var trailing json.RawMessage
	if err := dec.Decode(&trailing); err != io.EOF {
		return "", fmt.Errorf("invalid Docker stats response")
	}
	var fields map[string]json.RawMessage
	var v container.StatsResponse
	if json.Unmarshal(raw, &fields) != nil || len(fields) == 0 || json.Unmarshal(raw, &v) != nil {
		return "", fmt.Errorf("invalid Docker stats response")
	}
	if v.OSType == "" {
		// Pre-v29 stats omit os_type. Query the same pinned daemon, never the
		// client runtime OS; a failed/unknown lookup leaves OS metrics unknown.
		version, lookupErr := s.client.ServerVersion(ctx, client.ServerVersionOptions{})
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if lookupErr == nil {
			v.OSType = version.Os
		}
	}
	const unavailable = "—"
	cpu, mem, limit, memPct := unavailable, unavailable, unavailable, unavailable
	netIO, blockIO, pids := unavailable, unavailable, unavailable
	hasCPU := statsReported(raw, "cpu_stats", "cpu_usage", "total_usage") &&
		statsReported(raw, "precpu_stats", "cpu_usage", "total_usage") &&
		v.CPUStats.CPUUsage.TotalUsage >= v.PreCPUStats.CPUUsage.TotalUsage
	switch v.OSType {
	case "linux":
		// Docker CLI stats_helpers.go: Linux CPU deltas are nanoseconds;
		// memory excludes inactive file cache (cgroup v1 or v2).
		n := v.CPUStats.OnlineCPUs
		if n == 0 {
			n = uint32(len(v.CPUStats.CPUUsage.PercpuUsage))
		}
		if hasCPU && n > 0 && statsReported(raw, "cpu_stats", "system_cpu_usage") &&
			statsReported(raw, "precpu_stats", "system_cpu_usage") && v.CPUStats.SystemUsage > v.PreCPUStats.SystemUsage {
			pct := float64(v.CPUStats.CPUUsage.TotalUsage-v.PreCPUStats.CPUUsage.TotalUsage) /
				float64(v.CPUStats.SystemUsage-v.PreCPUStats.SystemUsage) * float64(n) * 100
			cpu = fmt.Sprintf("%.2f%%", pct)
		}
		used := v.MemoryStats.Usage
		cache, ok := v.MemoryStats.Stats["total_inactive_file"]
		if !ok {
			cache = v.MemoryStats.Stats["inactive_file"]
		}
		if cache < used {
			used -= cache
		}
		if statsReported(raw, "memory_stats", "usage") {
			mem = units.BytesSize(float64(used))
		}
		if statsReported(raw, "memory_stats", "limit") {
			limit = units.BytesSize(float64(v.MemoryStats.Limit))
			if mem != unavailable && v.MemoryStats.Limit > 0 {
				memPct = fmt.Sprintf("%.2f%%", float64(used)/float64(v.MemoryStats.Limit)*100)
			}
		}
		var entries []json.RawMessage
		blockRaw := statsField(raw, "blkio_stats", "io_service_bytes_recursive")
		if statsReported(raw, "blkio_stats", "io_service_bytes_recursive") && json.Unmarshal(blockRaw, &entries) == nil {
			known := true
			var read, write uint64
			for i, b := range v.BlkioStats.IoServiceBytesRecursive {
				if !statsReported(entries[i], "op") || !statsReported(entries[i], "value") || b.Op == "" {
					known = false
					continue
				}
				switch strings.ToLower(b.Op) {
				case "read":
					read += b.Value
				case "write":
					write += b.Value
				}
			}
			if known {
				blockIO = units.HumanSize(float64(read)) + " / " + units.HumanSize(float64(write))
			}
		}
	case "windows":
		// Docker CLI stats_helpers.go: Windows total_usage is in 100ns
		// intervals, normalized by elapsed time and daemon processor count.
		elapsed := v.Read.Sub(v.PreRead).Nanoseconds()
		if hasCPU && !v.Read.IsZero() && !v.PreRead.IsZero() && elapsed >= 100 && v.NumProcs > 0 {
			// Float multiplication avoids overflowing the interval denominator.
			intervals := float64(elapsed/100) * float64(v.NumProcs)
			cpu = fmt.Sprintf("%.2f%%", float64(v.CPUStats.CPUUsage.TotalUsage-v.PreCPUStats.CPUUsage.TotalUsage)/intervals*100)
		}
		if statsReported(raw, "memory_stats", "privateworkingset") {
			mem = units.BytesSize(float64(v.MemoryStats.PrivateWorkingSet))
		}
		// Windows does not report the Linux memory limit/percentage or PIDs.
		if statsReported(raw, "storage_stats", "read_size_bytes") && statsReported(raw, "storage_stats", "write_size_bytes") {
			blockIO = units.HumanSize(float64(v.StorageStats.ReadSizeBytes)) + " / " + units.HumanSize(float64(v.StorageStats.WriteSizeBytes))
		}
	}
	if statsReported(raw, "pids_stats", "current") {
		pids = fmt.Sprint(v.PidsStats.Current)
	}
	if statsReported(raw, "networks") {
		known := true
		var networks map[string]json.RawMessage
		_ = json.Unmarshal(fields["networks"], &networks) // SDK decode above validated its type.
		var rx, tx uint64
		for name, n := range v.Networks {
			if !statsReported(networks[name], "rx_bytes") || !statsReported(networks[name], "tx_bytes") {
				known = false
			}
			rx += n.RxBytes
			tx += n.TxBytes
		}
		if known {
			netIO = units.HumanSize(float64(rx)) + " / " + units.HumanSize(float64(tx))
		}
	}
	return fmt.Sprintf("CPUPerc: %s\nMemUsage: %s / %s\nMemPerc: %s\nNetIO: %s\nBlockIO: %s\nPIDs: %s", cpu, mem, limit, memPct, netIO, blockIO, pids), nil
}

// statsField follows JSON object keys without conflating missing/null with zero.
func statsField(raw json.RawMessage, path ...string) json.RawMessage {
	for _, key := range path {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return nil
		}
		raw = fields[key]
	}
	return raw
}

func statsReported(raw json.RawMessage, path ...string) bool {
	value := strings.TrimSpace(string(statsField(raw, path...)))
	return value != "" && value != "null"
}
