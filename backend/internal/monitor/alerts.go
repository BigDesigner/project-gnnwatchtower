package monitor

import (
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/incident"
	"gnnwatchtower/internal/models"
)

const (
	agentSilenceLimit    = 5 * time.Minute
	serviceFailuresToAck = 3
)

// alert records a monitoring event and forwards it to the notification channels.
func (p *Poller) alert(name, target, kind, detail string) {
	if p.notify != nil {
		p.notify(name, target, kind, detail)
		return
	}
	database.LogActivity("sistem", kind, name+" ("+target+")", detail)
	incident.DispatchAlert(name, target, kind, detail)
}

// checkAgentSilence reports agents that stopped sending data while their server still answers.
func (p *Poller) checkAgentSilence(now time.Time) {
	rows, err := database.DB.Query(`SELECT d.id,d.name,d.ip_address,d.agent_silent,m.recorded_at FROM devices d
 JOIN system_metrics m ON m.id=(SELECT MAX(id) FROM system_metrics WHERE device_id=d.id)
 WHERE d.monitoring_mode='server' AND d.is_agent_installed=1 AND d.monitoring_profile='active' AND d.status='online' AND d.agent_shutdown_at IS NULL`)
	if err != nil {
		log.Printf("[Monitor] Agent silence check failed: %v", err)
		return
	}
	type agent struct {
		id       int
		name, ip string
		last     time.Time
	}
	var silent []agent
	watch := map[int]time.Time{}
	for rows.Next() {
		var a agent
		var alerted bool
		var last sql.NullTime
		if err = rows.Scan(&a.id, &a.name, &a.ip, &alerted, &last); err != nil {
			rows.Close()
			return
		}
		// Reports missed while this server was stopped or the device was suspended do not count.
		since, known := p.agentWatch[a.id]
		if !known {
			since = now
		}
		watch[a.id] = since
		a.last = last.Time
		if !alerted && last.Valid && now.Sub(last.Time) > agentSilenceLimit && now.Sub(since) > agentSilenceLimit {
			silent = append(silent, a)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return
	}
	p.agentWatch = watch
	for _, a := range silent {
		err = database.WithWriteLock(func() error {
			_, e := database.DB.Exec(`UPDATE devices SET agent_silent=1 WHERE id=?`, a.id)
			return e
		})
		if err == nil {
			p.alert(a.name, a.ip, "AJAN SESSİZ UYARISI", fmt.Sprintf("Sunucu yanıt veriyor ancak ajan %s tarihinden beri rapor göndermiyor.", a.last.Local().Format("2006-01-02 15:04:05")))
		}
	}
}

// recordService stores a service result and alerts on the third consecutive failure.
func (p *Poller) recordService(s models.ServiceMonitored, status string, respTime int) {
	var name, ip, hostStatus string
	var failures int
	var alerted bool
	event := ""
	err := database.WithWriteLock(func() error {
		if e := database.DB.QueryRow(`SELECT d.name,d.ip_address,d.status,s.fail_count,s.alerted FROM services_monitored s JOIN devices d ON d.id=s.device_id WHERE s.id=?`, s.ID).Scan(&name, &ip, &hostStatus, &failures, &alerted); e != nil {
			return e
		}
		if status == "online" {
			failures = 0
			if alerted {
				alerted, event = false, "up"
			}
		} else if hostStatus == "online" {
			// While the whole host is down its own incident already covers the services.
			failures = min(failures+1, serviceFailuresToAck)
			if failures == serviceFailuresToAck && !alerted {
				alerted, event = true, "down"
			}
		}
		_, e := database.DB.Exec(`UPDATE services_monitored SET status=?,response_time_ms=?,last_check_at=CURRENT_TIMESTAMP,fail_count=?,alerted=? WHERE id=?`, status, respTime, failures, alerted, s.ID)
		return e
	})
	if err != nil {
		if err != sql.ErrNoRows {
			log.Printf("[Monitor] Service result could not be saved: %v", err)
		}
		return
	}
	target := fmt.Sprintf("%s:%d", ip, s.TargetPort)
	switch event {
	case "down":
		p.alert(name, target, "SERVİS KESİNTİSİ: "+s.Name, "Sunucu yanıt veriyor ancak servis art arda 3 kontrolde beklenen yanıtı vermedi.")
	case "up":
		p.alert(name, target, "SERVİS DÜZELDİ: "+s.Name, "Servis yeniden beklenen yanıtı veriyor.")
	}
}

// checkTLSExpiry alerts once per stage: inside the warning period, then at three days.
func (p *Poller) checkTLSExpiry(dev models.Device, expiry, now time.Time) {
	warning := 14
	if n, err := strconv.Atoi(strings.TrimSpace(database.Setting("tls_warning_days"))); err == nil && n >= 0 {
		warning = n
	}
	left := expiry.Sub(now)
	stage := 0
	if warning > 0 && left <= time.Duration(warning)*24*time.Hour {
		stage = 1
		if left <= 3*24*time.Hour {
			stage = 2
		}
	}
	var previous int
	var stored sql.NullTime
	if database.DB.QueryRow(`SELECT tls_alert_stage,tls_expires_at FROM devices WHERE id=?`, dev.ID).Scan(&previous, &stored) != nil {
		return
	}
	if stage == previous && stored.Valid && stored.Time.Equal(expiry) {
		return
	}
	err := database.WithWriteLock(func() error {
		_, e := database.DB.Exec(`UPDATE devices SET tls_expires_at=?,tls_alert_stage=? WHERE id=? AND ip_address=?`, expiry.UTC().Format("2006-01-02 15:04:05"), stage, dev.ID, dev.IPAddress)
		return e
	})
	if err == nil && stage > previous {
		p.alert(dev.Name, dev.IPAddress, fmt.Sprintf("SSL SERTİFİKASI UYARISI (%d)", stage), fmt.Sprintf("Sertifika %s tarihinde sona eriyor (kalan: %d gün).", expiry.Local().Format("2006-01-02 15:04"), int(left.Hours()/24)))
	}
}
