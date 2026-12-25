package incident

import (
	"fmt"
	"log"
	"strconv"
	"strings"

	"gnnwatchtower/internal/database"
)

// ResourceSample is one measured percentage. Kind is cpu, ram or disk.
type ResourceSample struct {
	Kind, Label string
	Value       float64
}

func resourceThreshold(kind string, fallback float64) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(database.Setting(kind+"_alert_threshold")), 64)
	if err != nil || n < 0 || n > 100 {
		return fallback
	}
	return n
}

// EvaluateResources alerts after five minutes above a threshold and clears five points below it.
// Reports more than two minutes apart do not count as one sustained breach.
func EvaluateResources(deviceID int, name, ip string, samples []ResourceSample) {
	limits := map[string]float64{"cpu": resourceThreshold("cpu", 95), "ram": resourceThreshold("ram", 95), "disk": resourceThreshold("disk", 90)}
	known := map[string]bool{}
	rows, err := database.DB.Query(`SELECT metric,alerted FROM resource_alerts WHERE device_id=?`, deviceID)
	if err != nil {
		return
	}
	for rows.Next() {
		var metric string
		var alerted bool
		if rows.Scan(&metric, &alerted) == nil {
			known[metric] = alerted
		}
	}
	rows.Close()

	type event struct{ kind, detail string }
	var events []event
	err = database.WithWriteLock(func() error {
		for _, s := range samples {
			key, limit := s.Kind+":"+s.Label, limits[s.Kind]
			alerted, exists := known[key]
			delete(known, key)
			if limit > 0 && s.Value >= limit {
				if _, e := database.DB.Exec(`INSERT INTO resource_alerts(device_id,metric,breached_at,last_breach_at) VALUES(?,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)
 ON CONFLICT(device_id,metric) DO UPDATE SET breached_at=CASE WHEN alerted=0 AND last_breach_at<datetime('now','-2 minutes') THEN CURRENT_TIMESTAMP ELSE breached_at END,last_breach_at=CURRENT_TIMESTAMP`, deviceID, key); e != nil {
					return e
				}
				res, e := database.DB.Exec(`UPDATE resource_alerts SET alerted=1 WHERE device_id=? AND metric=? AND alerted=0 AND breached_at<=datetime('now','-5 minutes')`, deviceID, key)
				if e != nil {
					return e
				}
				if n, _ := res.RowsAffected(); n > 0 {
					events = append(events, event{"KAYNAK UYARISI: " + s.Label, fmt.Sprintf("%s kullanımı en az 5 dakikadır eşiğin üzerinde: %%%.1f (eşik %%%.0f).", s.Label, s.Value, limit)})
				}
				continue
			}
			if !exists || (alerted && limit > 0 && s.Value > limit-5) {
				continue
			}
			if _, e := database.DB.Exec(`DELETE FROM resource_alerts WHERE device_id=? AND metric=?`, deviceID, key); e != nil {
				return e
			}
			if alerted && limit > 0 {
				events = append(events, event{"KAYNAK DÜZELDİ: " + s.Label, fmt.Sprintf("%s kullanımı eşiğin altına indi: %%%.1f.", s.Label, s.Value)})
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("[Alert Engine] Resource evaluation failed: %v", err)
		return
	}
	for _, e := range events {
		database.LogActivity("sistem", e.kind, name+" ("+ip+")", e.detail)
		DispatchAlert(name, ip, e.kind, e.detail)
	}
}
