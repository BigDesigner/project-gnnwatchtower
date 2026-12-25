package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// systemMetrics holds one local measurement round. A nil value was not measurable and is
// reported as null, never as zero.
type systemMetrics struct {
	CPUUsagePct  *float64    `json:"cpu_usage_pct"`
	RAMUsagePct  *float64    `json:"ram_usage_pct"`
	DiskUsagePct *float64    `json:"disk_usage_pct"`
	NetRxKBps    *float64    `json:"net_rx_kbps"`
	NetTxKBps    *float64    `json:"net_tx_kbps"`
	TempCelsius  *float64    `json:"temp_celsius"`
	Disks        []diskUsage `json:"disks,omitempty"`
}

type diskUsage struct {
	Mount      string  `json:"mount"`
	UsedPct    float64 `json:"used_pct"`
	TotalBytes uint64  `json:"total_bytes"`
}

func measured(v float64) *float64 {
	v = math.Round(v*10) / 10
	return &v
}

func measuredPct(v float64) *float64 { return measured(min(100, max(0, v))) }

func measuredText(v *float64, unit string) string {
	if v == nil {
		return "olculemedi"
	}
	return fmt.Sprintf("%0.1f%s", *v, unit)
}

// localMounts selects writable local volumes from /proc/self/mountinfo, once per device.
// Network filesystems are left out: a hung share would block the agent.
func localMounts(r io.Reader) []string {
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	sources := map[string]string{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		before, after, ok := strings.Cut(scanner.Text(), " - ")
		mount, fs := strings.Fields(before), strings.Fields(after)
		if !ok || len(mount) < 6 || len(fs) < 3 {
			continue
		}
		path, kind, source, options := unescape.Replace(mount[4]), fs[0], fs[1], ","+fs[2]+","
		// A later mount hides an earlier one at the same path.
		delete(sources, path)
		local := strings.HasPrefix(source, "/dev/") || kind == "zfs"
		if !local || strings.HasPrefix(source, "/dev/loop") || strings.HasPrefix(kind, "fuse") || kind == "squashfs" || kind == "iso9660" || strings.Contains(options, ",ro,") {
			continue
		}
		sources[path] = source
	}
	paths := make([]string, 0, len(sources))
	for path := range sources {
		paths = append(paths, path)
	}
	sort.Slice(paths, func(i, j int) bool {
		if len(paths[i]) != len(paths[j]) {
			return len(paths[i]) < len(paths[j])
		}
		return paths[i] < paths[j]
	})
	seen := map[string]bool{}
	var result []string
	for _, path := range paths {
		if !seen[sources[path]] {
			seen[sources[path]] = true
			result = append(result, path)
		}
	}
	return result
}

// counterRate converts two cumulative byte counters to KB/s; a reset counter has no rate.
func counterRate(now, previous uint64, seconds float64) *float64 {
	if now < previous || seconds <= 0 {
		return nil
	}
	return measured(float64(now-previous) / seconds / 1024)
}

func parseMilliCelsius(content []byte) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(string(content)), 64)
	if err != nil || v <= 0 {
		return nil
	}
	return measured(v / 1000)
}
