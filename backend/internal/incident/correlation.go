package incident

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gnnwatchtower/internal/database"
)

type reachabilityAlert struct{ name, ip, kind, detail string }

var correlationOnce sync.Once
var correlationEvents = make(chan reachabilityAlert, 512)

// DispatchAlert correlates reachability changes before using the bounded provider queue.
// Incident persistence is independent of this best-effort notification window.
func DispatchAlert(name, ip, kind, detail string) {
	if database.DB == nil {
		return
	}
	if kind != "DOWNTIME" && kind != "RECOVERY" {
		dispatchAlertNow(name, ip, kind, detail)
		return
	}
	correlationOnce.Do(func() { go correlateReachability() })
	select {
	case correlationEvents <- reachabilityAlert{name[:min(256, len(name))], ip, kind, detail[:min(4096, len(detail))]}:
	default:
		log.Print("[Alert Engine] Correlation queue full; incident retained without notification")
	}
}

func correlationThreshold() int {
	threshold := 3
	var value string
	if database.DB != nil && database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'power_outage_threshold_count'").Scan(&value) == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && n >= 2 {
			threshold = min(n, 100)
		}
	}
	return threshold
}

func correlateReachability() {
	down, recovered := make(map[string]reachabilityAlert), make(map[string]reachabilityAlert)
	var deadline time.Time
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case e := <-correlationEvents:
			if e.kind == "RECOVERY" {
				if _, pending := down[e.ip]; pending {
					delete(down, e.ip)
					continue
				}
				if len(recovered) < 4096 {
					recovered[e.ip] = e
				} else {
					log.Print("[Alert Engine] Recovery correlation capacity reached; incident retained")
				}
			} else {
				delete(recovered, e.ip)
				if len(down) < 4096 {
					down[e.ip] = e
				} else {
					log.Print("[Alert Engine] Outage correlation capacity reached; incident retained")
				}
			}
			if deadline.IsZero() {
				deadline = time.Now().Add(time.Minute)
			}
		case now := <-ticker.C:
			if deadline.IsZero() || now.Before(deadline) {
				continue
			}
			threshold := correlationThreshold()
			flushReachability(down, threshold, "TOPLU KESİNTİ")
			flushReachability(recovered, threshold, "TOPLU RECOVERY")
			clear(down)
			clear(recovered)
			deadline = time.Time{}
		}
	}
}

func flushReachability(events map[string]reachabilityAlert, threshold int, kind string) {
	if len(events) < threshold {
		for _, e := range events {
			dispatchAlertNow(e.name, e.ip, e.kind, e.detail)
		}
		return
	}
	keys := make([]string, 0, len(events))
	for ip := range events {
		keys = append(keys, ip)
	}
	sort.Strings(keys)
	detail := fmt.Sprintf("60 saniyelik pencerede %d cihaz için erişilebilirlik değişti. Kök neden doğrulanmadı. Olay kayıtları cihaz bazında tutulur.", len(events))
	for _, ip := range keys[:min(10, len(keys))] {
		e := events[ip]
		name := []rune(e.name)
		detail += fmt.Sprintf("\n%s (%s)", string(name[:min(80, len(name))]), ip)
	}
	dispatchAlertNow(fmt.Sprintf("%d cihaz", len(events)), "-", kind, detail)
}
