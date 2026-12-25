package api

import (
	"database/sql"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/incident"
	"gnnwatchtower/internal/models"
)

const maxReportedDisks = 64

func measuredPercent(v *float64, zeroAllowed bool) *float64 {
	if v == nil || *v < 0 || *v > 100 || (*v == 0 && !zeroAllowed) {
		return nil
	}
	return v
}

func validDisks(reported []models.DiskUsage) []models.DiskUsage {
	var disks []models.DiskUsage
	seen := map[string]bool{}
	for _, d := range reported {
		d.Mount = strings.TrimSpace(d.Mount)
		if d.Mount == "" || len(d.Mount) > 256 || seen[d.Mount] || d.UsedPct < 0 || d.UsedPct > 100 || d.TotalBytes == 0 {
			continue
		}
		seen[d.Mount] = true
		if disks = append(disks, d); len(disks) == maxReportedDisks {
			break
		}
	}
	return disks
}

func resourceSamples(cpu, ram, disk *float64, disks []models.DiskUsage) []incident.ResourceSample {
	var samples []incident.ResourceSample
	if cpu != nil {
		samples = append(samples, incident.ResourceSample{Kind: "cpu", Label: "CPU", Value: *cpu})
	}
	if ram != nil {
		samples = append(samples, incident.ResourceSample{Kind: "ram", Label: "Bellek", Value: *ram})
	}
	for _, d := range disks {
		samples = append(samples, incident.ResourceSample{Kind: "disk", Label: "Disk " + d.Mount, Value: d.UsedPct})
	}
	if len(disks) == 0 && disk != nil {
		samples = append(samples, incident.ResourceSample{Kind: "disk", Label: "Sistem diski", Value: *disk})
	}
	return samples
}

// telemetryHistory averages stored samples into at most about 240 points, newest first.
// Periods without samples stay absent instead of being interpolated.
func telemetryHistory(deviceID, hours int) ([]gin.H, int, error) {
	bucket := max(15, hours*3600/240)
	since := time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Format("2006-01-02 15:04:05")
	rows, err := database.DB.Query(`SELECT AVG(cpu_usage_pct),AVG(ram_usage_pct),AVG(disk_usage_pct),AVG(temperature_celsius),AVG(net_rx_kbps),AVG(net_tx_kbps),MAX(CAST(strftime('%s',recorded_at) AS INTEGER))
 FROM system_metrics WHERE device_id=? AND recorded_at>=? GROUP BY CAST(strftime('%s',recorded_at) AS INTEGER)/? ORDER BY 7 DESC`, deviceID, since, bucket)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	points := []gin.H{}
	for rows.Next() {
		var cpu, ram, disk, temp, rx, tx sql.NullFloat64
		var at int64
		if err = rows.Scan(&cpu, &ram, &disk, &temp, &rx, &tx, &at); err != nil {
			return nil, 0, err
		}
		points = append(points, gin.H{"cpu": telemetryNumber(cpu), "ram": telemetryNumber(ram), "disk": telemetryNumber(disk), "temp": telemetryNumber(temp), "net_rx": telemetryNumber(rx), "net_tx": telemetryNumber(tx), "recorded_at": time.Unix(at, 0).UTC().Format(time.RFC3339)})
	}
	return points, bucket, rows.Err()
}
