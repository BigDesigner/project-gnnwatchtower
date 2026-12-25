package monitor

import (
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/incident"
	"gnnwatchtower/internal/models"
	"gnnwatchtower/internal/netpolicy"
)

// Poller manages continuous device & service checks
type Poller struct {
	ticker       *time.Ticker
	stopChan     chan struct{}
	mu           sync.Mutex
	icmpProbe    func(string, time.Duration) (bool, *float64, error)
	websiteProbe func(string, time.Duration) websiteResult
	serviceProbe func(models.ServiceMonitored, string)
	notify       func(string, string, string, string)
	// First time each agent became eligible for the silence check in this process.
	agentWatch map[int]time.Time
}

var GlobalPoller *Poller
var sharedNetTransport = netpolicy.Transport()

func StartPoller(interval time.Duration) *Poller {
	p := &Poller{
		ticker:   time.NewTicker(interval),
		stopChan: make(chan struct{}),
	}
	GlobalPoller = p

	go p.run()
	log.Printf("[Monitor] Device polling engine started with interval %v", interval)
	return p
}

func (p *Poller) Stop() {
	if p.ticker != nil {
		p.ticker.Stop()
	}
	close(p.stopChan)
}

func (p *Poller) run() {
	// Initial poll on startup
	p.pollDevices()

	for {
		select {
		case <-p.ticker.C:
			p.pollDevices()
		case <-p.stopChan:
			return
		}
	}
}

func (p *Poller) pollDevices() {
	if database.DB == nil {
		return
	}
	rows, err := database.DB.Query(`SELECT id,name,ip_address,device_type,monitoring_mode,monitoring_profile,check_interval_seconds,status,last_checked_at FROM devices WHERE monitoring_profile NOT IN ('paused','maintenance')`)
	if err != nil {
		log.Printf("[Monitor] Cannot load inventory: %v", err)
		return
	}
	var devices []models.Device
	for rows.Next() {
		var d models.Device
		var checked sql.NullTime
		if err = rows.Scan(&d.ID, &d.Name, &d.IPAddress, &d.DeviceType, &d.MonitoringMode, &d.MonitoringProfile, &d.CheckIntervalSeconds, &d.Status, &checked); err != nil {
			rows.Close()
			return
		}
		if checked.Valid {
			d.LastCheckedAt = &checked.Time
		}
		if d.LastCheckedAt == nil || time.Since(*d.LastCheckedAt) >= models.CheckCadence(d) {
			devices = append(devices, d)
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return
	}
	rows.Close()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 20)
	for _, d := range devices {
		wg.Add(1)
		sem <- struct{}{}
		go func(d models.Device) { defer wg.Done(); defer func() { <-sem }(); p.checkSingleDevice(d) }(d)
	}
	wg.Wait()
	p.checkAgentSilence(time.Now())
}

func (p *Poller) checkSingleDevice(dev models.Device) {
	// Re-read policy before dispatch; never trust a stale caller's category/profile/target.
	var checked sql.NullTime
	err := database.DB.QueryRow(`SELECT name,ip_address,device_type,monitoring_mode,monitoring_profile,check_interval_seconds,status,last_checked_at FROM devices WHERE id=?`, dev.ID).Scan(&dev.Name, &dev.IPAddress, &dev.DeviceType, &dev.MonitoringMode, &dev.MonitoringProfile, &dev.CheckIntervalSeconds, &dev.Status, &checked)
	if err != nil || dev.MonitoringProfile == "paused" || dev.MonitoringProfile == "maintenance" {
		return
	}
	if checked.Valid && time.Since(checked.Time) < models.CheckCadence(dev) {
		return
	}
	safe := dev
	if err = models.NormalizeDevice(&safe); err != nil || safe.MonitoringMode != dev.MonitoringMode {
		_ = database.WithWriteLock(func() error {
			_, _ = database.DB.Exec(`UPDATE devices SET status='unknown',last_checked_at=CURRENT_TIMESTAMP,last_probe_latency_ms=NULL,probe_error='Geçersiz hedef veya izleme politikası' WHERE id=?`, dev.ID)
			return nil
		})
		return
	}
	var online bool
	var rtt *float64
	httpResult := ""
	if dev.MonitoringMode == models.ModeWebsite {
		probe := p.websiteProbe
		if probe == nil {
			probe = checkWebsiteReachability
		}
		result := probe(dev.IPAddress, 3*time.Second)
		online = result.Online
		if result.Code > 0 {
			rtt = &result.LatencyMS
			httpResult = fmt.Sprintf("HTTP %d · %s", result.Code, result.Proto)
		} else if result.CertificateInvalid {
			httpResult = "TLS sertifikası geçersiz veya süresi dolmuş"
		} else {
			httpResult = "HTTP yanıtı alınamadı"
		}
		if result.TLSExpiry != nil {
			p.checkTLSExpiry(dev, *result.TLSExpiry, time.Now())
		}
	} else {
		probe := p.icmpProbe
		if probe == nil {
			probe = ProbeICMP
		}
		replyTimeout := time.Second
		if dev.MonitoringMode == models.ModeICMP {
			replyTimeout = 3 * time.Second
		}
		online, rtt, err = probe(dev.IPAddress, replyTimeout)
	}
	if err != nil {
		_ = database.WithWriteLock(func() error {
			_, _ = database.DB.Exec(`UPDATE devices SET status='unknown',last_checked_at=CURRENT_TIMESTAMP,last_probe_latency_ms=NULL,probe_error='Yerel ICMP kontrolü çalıştırılamadı' WHERE id=? AND monitoring_profile NOT IN ('paused','maintenance') AND monitoring_mode=? AND ip_address=?`, dev.ID, dev.MonitoringMode, dev.IPAddress)
			return nil
		})
		return
	}
	status := "offline"
	if online {
		status = "online"
	}
	if err = p.recordObservation(dev, status, rtt, httpResult); err != nil {
		log.Printf("[Monitor] Observation persistence failed: %v", err)
		return
	}
	if dev.MonitoringMode == models.ModeServer {
		p.pollDeviceServices(dev.ID, dev.IPAddress)
	}
}

// Time a host may keep answering after its agent announced a clean shutdown.
const shutdownGrace = 3 * time.Minute

// A completed observation and its incident transition commit atomically.
func (p *Poller) recordObservation(dev models.Device, status string, rtt *float64, httpResult string) error {
	var event, mode string
	var incidentID int
	err := database.WithWriteLock(func() error {
		tx, err := database.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var previous, profile, address, previousProbeNote string
		var shutdown sql.NullTime
		if err = tx.QueryRow(`SELECT status,monitoring_mode,monitoring_profile,ip_address,probe_error,agent_shutdown_at FROM devices WHERE id=?`, dev.ID).Scan(&previous, &mode, &profile, &address, &previousProbeNote, &shutdown); err != nil {
			return err
		}
		if mode != dev.MonitoringMode || address != dev.IPAddress || profile == "paused" || profile == "maintenance" {
			return nil
		}
		observedOnline := status == "online"
		probeNote := ""
		// A recent authenticated report proves reachability even if one ICMP reply is lost.
		// Recheck inside the transaction so a concurrent heartbeat cannot be overwritten.
		// A clean shutdown notice makes the last report obsolete, however recent it is.
		const agentCovers = "ICMP yanıtı yok; güncel ajan raporu var"
		if status == "offline" && mode == models.ModeServer && !shutdown.Valid {
			var installed bool
			var reported sql.NullTime
			if err = tx.QueryRow(`SELECT d.is_agent_installed,m.recorded_at FROM devices d LEFT JOIN system_metrics m ON m.id=(SELECT MAX(id) FROM system_metrics WHERE device_id=d.id) WHERE d.id=?`, dev.ID).Scan(&installed, &reported); err != nil {
				return err
			}
			if installed && reported.Valid && time.Since(reported.Time) >= -30*time.Second && time.Since(reported.Time) <= 90*time.Second {
				status = "online"
				rtt = nil
				probeNote = agentCovers
			}
		}
		// Confirm three scheduled failures without extra packets or protocol fallback.
		const pendingICMP = "ICMP yanıtı alınamadı; doğrulama bekleniyor"
		const secondICMP = "ICMP yanıtı alınamadı (2/3); doğrulama bekleniyor"
		const pendingHTTP = "Web yanıtı alınamadı; doğrulama bekleniyor"
		const secondHTTP = "Web yanıtı alınamadı (2/3); doğrulama bekleniyor"
		first, second := pendingICMP, secondICMP
		if mode == models.ModeWebsite {
			first, second = pendingHTTP, secondHTTP
		}
		// An announced shutdown, or pings already failing while the agent still reported, needs no extra confirmation.
		confirmed := mode == models.ModeServer && (shutdown.Valid || previousProbeNote == agentCovers)
		if status == "offline" && previous != "offline" && !confirmed {
			if previous != "unknown" || previousProbeNote != second {
				status = "unknown"
				probeNote = first
				if previous == "unknown" && previousProbeNote == first {
					probeNote = second
				}
				rtt = nil
			}
		}
		response := 0
		if rtt != nil {
			response = int(*rtt)
		}
		_, err = tx.Exec(`UPDATE devices SET status=?,last_checked_at=CURRENT_TIMESTAMP,last_probe_latency_ms=?,probe_error=?,http_result=?,response_time_ms=?,last_seen_at=CASE WHEN ? THEN CURRENT_TIMESTAMP ELSE last_seen_at END,last_status_change_at=CASE WHEN status!=? THEN CURRENT_TIMESTAMP ELSE last_status_change_at END,updated_at=CURRENT_TIMESTAMP WHERE id=?`, status, rtt, probeNote, httpResult, response, observedOnline, status, dev.ID)
		if err != nil {
			return err
		}
		if status == "offline" && previous != "offline" {
			var count int
			if err = tx.QueryRow(`SELECT COUNT(*) FROM downtime_incidents WHERE device_id=? AND resolved_at IS NULL`, dev.ID).Scan(&count); err != nil {
				return err
			}
			if count == 0 {
				res, e := tx.Exec(`INSERT INTO downtime_incidents(device_id,started_at,classified_cause,auto_detection_hypothesis) VALUES(?,CURRENT_TIMESTAMP,'unclassified','İzleme yöntemiyle yanıt alınamadı; güç durumu doğrulanmadı')`, dev.ID)
				if e != nil {
					return e
				}
				id, _ := res.LastInsertId()
				incidentID = int(id)
				event = "DOWNTIME"
			}
		} else if status == "online" && !(shutdown.Valid && time.Since(shutdown.Time) < shutdownGrace) {
			// A host answers pings for a while after announcing its shutdown; that is not a recovery.
			res, e := tx.Exec(`UPDATE downtime_incidents SET resolved_at=CURRENT_TIMESTAMP,duration_seconds=MAX(0,CAST(strftime('%s','now')-strftime('%s',started_at) AS INTEGER)) WHERE device_id=? AND resolved_at IS NULL`, dev.ID)
			if e != nil {
				return e
			}
			n, _ := res.RowsAffected()
			if n > 0 {
				event = "RECOVERY"
			}
		}
		return tx.Commit()
	})
	if err != nil {
		return err
	}
	if event != "" {
		if p.notify != nil {
			p.notify(dev.Name, dev.IPAddress, event, "Erişilebilirlik durumu değişti")
		} else {
			if incidentID > 0 {
				incident.EvaluateSimultaneousOutages(dev.ID, incidentID)
			}
			detail := "Erişilebilirlik durumu değişti; donanım sağlığı ölçülmedi."
			if mode == models.ModeICMP {
				detail = "ICMP erişilebilirliği değişti; yanıtsızlık filtreleme veya ağ yolundan kaynaklanabilir. Güç ve donanım sağlığı doğrulanmadı."
			}
			incident.DispatchAlert(dev.Name, dev.IPAddress, event, detail)
		}
	}
	return nil
}

func isDisallowedHostOrIP(hostStr string) bool {
	h := strings.TrimSpace(strings.ToLower(hostStr))
	if strings.Contains(h, "://") {
		u, err := url.Parse(h)
		if err != nil {
			return true
		}
		h = u.Hostname()
	} else if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	if h == "" || h == "metadata.google.internal" || h == "instance-data" {
		return true
	}
	ip := net.ParseIP(h)
	var ips []net.IP
	if ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, err := net.LookupIP(h)
		if err != nil {
			return false
		}
		ips = resolved
	}
	for _, ip := range ips {
		if ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() || ip.Equal(net.IPv4bcast) {
			return true
		}
	}
	return false
}

type websiteResult struct {
	Online             bool
	LatencyMS          float64
	Code               int
	Proto              string
	TLSExpiry          *time.Time
	CertificateInvalid bool
}

func checkWebsiteReachability(targetURL string, timeout time.Duration) websiteResult {
	urlStr := targetURL
	if !strings.HasPrefix(urlStr, "http://") && !strings.HasPrefix(urlStr, "https://") {
		urlStr = "https://" + urlStr
	}

	parsedURL, err := url.Parse(urlStr)
	if err != nil || isDisallowedHostOrIP(parsedURL.Hostname()) {
		return websiteResult{}
	}

	client := &http.Client{
		Transport: sharedNetTransport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			if !strings.EqualFold(req.URL.Scheme, parsedURL.Scheme) || !strings.EqualFold(req.URL.Host, parsedURL.Host) || req.URL.User != nil {
				return http.ErrUseLastResponse
			}
			if isDisallowedHostOrIP(req.URL.Hostname()) {
				return fmt.Errorf("SSRF protection: redirect to link-local or cloud metadata address blocked")
			}
			return nil
		},
	}

	start := time.Now()
	resp, err := client.Get(urlStr)
	if err != nil {
		return websiteResult{CertificateInvalid: invalidCertificate(err)}
	}
	defer resp.Body.Close()

	return evaluateWebsite(resp, time.Since(start))
}

func invalidCertificate(err error) bool {
	var certErr *tls.CertificateVerificationError
	return errors.As(err, &certErr)
}

func evaluateWebsite(resp *http.Response, elapsed time.Duration) websiteResult {
	result := websiteResult{LatencyMS: float64(elapsed.Microseconds()) / 1000.0, Code: resp.StatusCode, Proto: "HTTP"}
	if resp.TLS != nil {
		result.Proto = "HTTPS"
		if len(resp.TLS.PeerCertificates) > 0 {
			expiry := resp.TLS.PeerCertificates[0].NotAfter
			result.TLSExpiry = &expiry
		}
	}
	// Redirects and authentication prompts prove the site is up; a missing page does not.
	result.Online = resp.StatusCode < 500 && resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusGone
	return result
}

func (p *Poller) pollDeviceServices(deviceID int, ipAddress string) {
	rows, err := database.DB.Query(`
		SELECT id, name, check_type, target_port, target_path, expected_status_code
		FROM services_monitored
		WHERE device_id = $1 AND EXISTS (SELECT 1 FROM devices WHERE id=$1 AND monitoring_mode='server' AND monitoring_profile NOT IN ('paused','maintenance'))
	`, deviceID)
	if err != nil {
		return
	}
	defer rows.Close()

	var services []models.ServiceMonitored
	for rows.Next() {
		var s models.ServiceMonitored
		var targetPath sql.NullString
		if err := rows.Scan(&s.ID, &s.Name, &s.CheckType, &s.TargetPort, &targetPath, &s.ExpectedStatusCode); err != nil {
			continue
		}
		if targetPath.Valid {
			s.TargetPath = targetPath.String
		}

		services = append(services, s)
	}
	rows.Close()
	for _, s := range services {
		if p.serviceProbe != nil {
			p.serviceProbe(s, ipAddress)
		} else {
			p.checkSingleService(s, ipAddress)
		}
	}
}

func (p *Poller) checkSingleService(s models.ServiceMonitored, ip string) {
	var allowed int
	if database.DB.QueryRow(`SELECT COUNT(*) FROM services_monitored s JOIN devices d ON d.id=s.device_id WHERE s.id=? AND d.monitoring_mode='server' AND d.monitoring_profile NOT IN ('paused','maintenance') AND d.ip_address=?`, s.ID, ip).Scan(&allowed) != nil || allowed != 1 {
		return
	}
	startTime := time.Now()
	serviceStatus := "offline"
	respTime := 0

	switch s.CheckType {
	case "tcp_port":
		addr := net.JoinHostPort(ip, strconv.Itoa(s.TargetPort))
		conn, err := net.DialTimeout("tcp", addr, 1*time.Second)
		if err == nil {
			_ = conn.Close()
			serviceStatus = "online"
			respTime = int(time.Since(startTime).Milliseconds())
		}
	case "http":
		targetURL := fmt.Sprintf("http://%s%s", net.JoinHostPort(ip, strconv.Itoa(s.TargetPort)), s.TargetPath)
		client := http.Client{Transport: sharedNetTransport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Get(targetURL)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == s.ExpectedStatusCode || (s.ExpectedStatusCode == 0 && resp.StatusCode >= 200 && resp.StatusCode < 400) {
				serviceStatus = "online"
			} else {
				serviceStatus = "degraded"
			}
			respTime = int(time.Since(startTime).Milliseconds())
		}
	default:
		return // Never report a status for a check that was not executed.
	}

	p.recordService(s, serviceStatus, respTime)
}
