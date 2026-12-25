package incident

import (
	"path/filepath"
	"testing"
	"time"

	"gnnwatchtower/internal/database"
)

func TestResourceAlertLifecycle(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode) VALUES(1,'S','192.0.2.1','linux','server')`)
	report := func(v float64) { EvaluateResources(1, "S", "192.0.2.1", []ResourceSample{{"disk", "Disk /", v}}) }
	want := func(n int, why string) {
		t.Helper()
		var got int
		if err := db.QueryRow(`SELECT COUNT(*) FROM activity_log`).Scan(&got); err != nil || got != n {
			t.Fatalf("%s: records=%d want=%d err=%v", why, got, n, err)
		}
	}
	report(95)
	want(0, "single spike")
	exec(`UPDATE resource_alerts SET breached_at=datetime('now','-6 minutes'),last_breach_at=datetime('now','-5 minutes')`)
	report(95)
	want(0, "reporting gap counted as sustained")
	exec(`UPDATE resource_alerts SET breached_at=datetime('now','-6 minutes')`)
	report(95)
	report(96)
	want(1, "sustained breach")
	report(87)
	want(1, "hysteresis")
	report(80)
	want(2, "recovery")
	exec(`UPDATE system_settings SET value='0' WHERE key='disk_alert_threshold'`)
	report(100)
	var rows int
	db.QueryRow(`SELECT COUNT(*) FROM resource_alerts`).Scan(&rows)
	if rows != 0 {
		t.Fatal("disabled threshold tracked")
	}
}

func TestReachabilityCorrelation(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if correlationThreshold() != 3 {
		t.Fatal("default threshold")
	}
	for value, want := range map[string]int{"1": 3, "x": 3, "5": 5, "9999": 100} {
		if _, err = db.Exec(`UPDATE system_settings SET value=? WHERE key='power_outage_threshold_count'`, value); err != nil {
			t.Fatal(err)
		}
		if got := correlationThreshold(); got != want {
			t.Errorf("threshold %q=%d want %d", value, got, want)
		}
	}
	// An outage that recovers inside the window cancels out instead of alerting twice.
	DispatchAlert("S", "192.0.2.9", "DOWNTIME", "")
	DispatchAlert("S", "192.0.2.9", "RECOVERY", "")
	for deadline := time.Now().Add(2 * time.Second); len(correlationEvents) > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("events not consumed")
		}
	}
}
