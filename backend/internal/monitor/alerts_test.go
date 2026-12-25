package monitor

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/models"
)

func fixture(t *testing.T) (*sql.DB, *Poller, *[]string) {
	t.Helper()
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	events := &[]string{}
	return db, &Poller{notify: func(_, _, event, _ string) { *events = append(*events, event) }}, events
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func observe(t *testing.T, db *sql.DB, p *Poller, id int) {
	t.Helper()
	mustExec(t, db, `UPDATE devices SET last_checked_at=NULL WHERE id=?`, id)
	p.checkSingleDevice(models.Device{ID: id})
}

func scan[T any](t *testing.T, db *sql.DB, query string) (v T) {
	t.Helper()
	if err := db.QueryRow(query).Scan(&v); err != nil {
		t.Fatal(query, err)
	}
	return v
}

func TestCleanShutdownIsNotReportedAsRecoveryOrOutage(t *testing.T) {
	db, p, events := fixture(t)
	mustExec(t, db, `INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode,is_agent_installed,status,agent_shutdown_at) VALUES(1,'S','192.0.2.1','linux','server',1,'offline',CURRENT_TIMESTAMP);
 INSERT INTO system_metrics(device_id,cpu_usage_pct) VALUES(1,5);
 INSERT INTO downtime_incidents(device_id,started_at,classified_cause) VALUES(1,CURRENT_TIMESTAMP,'planned_maintenance')`)
	online := true
	p.icmpProbe = func(string, time.Duration) (bool, *float64, error) { return online, nil, nil }
	observe(t, db, p, 1) // the host still answers while it shuts down
	online = false
	observe(t, db, p, 1)
	observe(t, db, p, 1)
	if len(*events) != 0 {
		t.Fatalf("clean shutdown produced %v", *events)
	}
	if n := scan[int](t, db, `SELECT COUNT(*) FROM downtime_incidents`); n != 1 {
		t.Fatalf("incidents=%d", n)
	}
	if s := scan[string](t, db, `SELECT status FROM devices`); s != "offline" {
		t.Fatalf("status=%s", s)
	}
	online = true
	mustExec(t, db, `UPDATE devices SET agent_shutdown_at=datetime('now','-10 minutes')`)
	observe(t, db, p, 1)
	if !reflect.DeepEqual(*events, []string{"RECOVERY"}) {
		t.Fatalf("return not reported: %v", *events)
	}
}

func TestServerAndWebsiteNeedThreeFailures(t *testing.T) {
	db, p, events := fixture(t)
	mustExec(t, db, `INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode,status) VALUES(1,'S','192.0.2.1','linux','server','online'),(2,'W','https://example.test','website','website','online')`)
	p.icmpProbe = func(string, time.Duration) (bool, *float64, error) { return false, nil, nil }
	p.websiteProbe = func(string, time.Duration) websiteResult { return websiteResult{} }
	for _, id := range []int{1, 2} {
		*events = nil
		observe(t, db, p, id)
		observe(t, db, p, id)
		if len(*events) != 0 {
			t.Fatalf("device %d alerted early: %v", id, *events)
		}
		observe(t, db, p, id)
		observe(t, db, p, id)
		if !reflect.DeepEqual(*events, []string{"DOWNTIME"}) {
			t.Fatalf("device %d: %v", id, *events)
		}
	}
}

func TestAgentSilence(t *testing.T) {
	db, p, events := fixture(t)
	mustExec(t, db, `INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode,is_agent_installed,status) VALUES(1,'S','192.0.2.1','linux','server',1,'online');
 INSERT INTO system_metrics(device_id,cpu_usage_pct,recorded_at) VALUES(1,5,datetime('now','-1 hour'))`)
	now := time.Now()
	p.checkAgentSilence(now) // first sight, for example after this server was restarted
	p.checkAgentSilence(now.Add(4 * time.Minute))
	if len(*events) != 0 {
		t.Fatalf("alerted without its own observation period: %v", *events)
	}
	p.checkAgentSilence(now.Add(6 * time.Minute))
	p.checkAgentSilence(now.Add(7 * time.Minute))
	if len(*events) != 1 || !strings.Contains((*events)[0], "AJAN SESSİZ") {
		t.Fatalf("events=%v", *events)
	}
}

func TestServiceAlertsOnlyWhileHostAnswers(t *testing.T) {
	db, p, events := fixture(t)
	mustExec(t, db, `INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode,status) VALUES(1,'S','192.0.2.1','linux','server','offline');
 INSERT INTO services_monitored(id,device_id,name,target_port) VALUES(1,1,'SQL',1433)`)
	s := models.ServiceMonitored{ID: 1, Name: "SQL", TargetPort: 1433}
	for range 4 {
		p.recordService(s, "offline", 0)
	}
	if len(*events) != 0 {
		t.Fatalf("host outage duplicated: %v", *events)
	}
	mustExec(t, db, `UPDATE devices SET status='online'`)
	for range 5 {
		p.recordService(s, "offline", 0)
	}
	p.recordService(s, "online", 3)
	p.recordService(s, "online", 3)
	if !reflect.DeepEqual(*events, []string{"SERVİS KESİNTİSİ: SQL", "SERVİS DÜZELDİ: SQL"}) {
		t.Fatalf("events=%v", *events)
	}
}

func TestTLSExpiryStages(t *testing.T) {
	db, p, events := fixture(t)
	mustExec(t, db, `INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode) VALUES(1,'W','https://example.test','website','website')`)
	dev := models.Device{ID: 1, Name: "W", IPAddress: "https://example.test"}
	now := time.Now().Truncate(time.Second)
	day := 24 * time.Hour
	expiry := now.Add(20 * day)
	for _, step := range []struct {
		expiry, at time.Time
		total      int
	}{{expiry, now, 0}, {expiry, now.Add(7 * day), 1}, {expiry, now.Add(8 * day), 1}, {expiry, now.Add(18 * day), 2}, {expiry, now.Add(19 * day), 2},
		{now.Add(110 * day), now.Add(19 * day), 2}, {now.Add(110 * day), now.Add(100 * day), 3}} {
		p.checkTLSExpiry(dev, step.expiry, step.at)
		if len(*events) != step.total {
			t.Fatalf("expiry in %v: events=%v", step.expiry.Sub(step.at), *events)
		}
	}
	mustExec(t, db, `UPDATE system_settings SET value='0' WHERE key='tls_warning_days'`)
	mustExec(t, db, `UPDATE devices SET tls_alert_stage=0`)
	p.checkTLSExpiry(dev, now.Add(day), now)
	if len(*events) != 3 {
		t.Fatal("disabled warning was sent")
	}
}

func TestWebsiteStatusCodes(t *testing.T) {
	for code, want := range map[int]bool{200: true, 401: true, 403: true, 429: true, 404: false, 410: false, 500: false, 503: false} {
		got := evaluateWebsite(&http.Response{StatusCode: code}, time.Millisecond)
		if got.Online != want || got.Code != code || got.TLSExpiry != nil {
			t.Errorf("HTTP %d: %+v", code, got)
		}
	}
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := http.Get(srv.URL); !invalidCertificate(err) {
		t.Fatalf("untrusted certificate not recognised: %v", err)
	}
	resp, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := evaluateWebsite(resp, 0); got.TLSExpiry == nil || !got.TLSExpiry.Equal(srv.Certificate().NotAfter) || got.Proto != "HTTPS" {
		t.Fatalf("certificate expiry not read: %+v", got)
	}
}
