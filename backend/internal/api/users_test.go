package api

import (
	"bytes"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gnnwatchtower/internal/database"
)

type apiFixture struct {
	t      *testing.T
	db     *sql.DB
	router *gin.Engine
}

func newAPIFixture(t *testing.T) apiFixture {
	t.Helper()
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return apiFixture{t, db, SetupRouter(nil)}
}

func (f apiFixture) session(username, role string) string {
	token := "session-" + f.t.Name() + "-" + username
	sessionsMu.Lock()
	activeSessions[token] = sessionInfo{Username: username, Role: role, ExpiresAt: time.Now().Add(time.Hour)}
	sessionsMu.Unlock()
	f.t.Cleanup(func() { sessionsMu.Lock(); delete(activeSessions, token); sessionsMu.Unlock() })
	return token
}

func (f apiFixture) call(token, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	f.router.ServeHTTP(w, req)
	return w
}

func (f apiFixture) expect(want int, token, method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	w := f.call(token, method, path, body)
	if w.Code != want {
		f.t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body.String())
	}
	return w
}

func TestViewerCannotChangeOrReadSecrets(t *testing.T) {
	f := newAPIFixture(t)
	const agentToken = "0123456789abcdef0123456789abcdef"
	if _, err := f.db.Exec(`INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode,is_agent_installed,agent_token) VALUES(1,'S','192.0.2.1','linux','server',1,?)`, agentToken); err != nil {
		t.Fatal(err)
	}
	viewer, admin := f.session("izleyici", roleViewer), f.session("admin", roleAdmin)
	allowed := map[string]bool{
		"GET /api/auth/me": true, "POST /api/auth/logout": true, "POST /api/auth/change-password": true, "GET /api/dashboard/stats": true,
		"GET /api/devices": true, "GET /api/devices/:id/telemetry": true, "GET /api/system/gateway-health": true, "GET /api/incidents": true,
	}
	checked := 0
	for _, r := range f.router.Routes() {
		if allowed[r.Method+" "+r.Path] || !strings.HasPrefix(r.Path, "/api/") {
			continue
		}
		path := strings.NewReplacer(":id", "1", ":serviceId", "1").Replace(r.Path)
		// Routes that answer without a session are the public agent and login endpoints.
		if strings.Contains(f.call("", r.Method, path, "{}").Body.String(), "Yetkilendirme gerekli") {
			checked++
			f.expect(403, viewer, r.Method, path, "{}")
		}
	}
	if checked < 20 {
		t.Fatalf("only %d administrator routes found", checked)
	}
	if body := f.expect(200, viewer, "GET", "/api/devices", "").Body.String(); strings.Contains(body, agentToken) {
		t.Fatal("viewer received an agent token")
	}
	if body := f.expect(200, admin, "GET", "/api/devices", "").Body.String(); !strings.Contains(body, agentToken) {
		t.Fatal("administrator lost the agent token")
	}
}

func TestUserLifecycleAndActivity(t *testing.T) {
	f := newAPIFixture(t)
	admin := f.session("admin", roleAdmin)
	const secret = "gecici-parola-1"
	f.expect(400, admin, "POST", "/api/users", `{"username":"x","password":"`+secret+`","role":"viewer"}`)
	f.expect(400, admin, "POST", "/api/users", `{"username":"ayse","password":"kisa","role":"viewer"}`)
	f.expect(400, admin, "POST", "/api/users", `{"username":"ayse","password":"`+secret+`","role":"root"}`)
	f.expect(201, admin, "POST", "/api/users", `{"username":"Ayse","password":"`+secret+`","role":"viewer"}`)
	f.expect(409, admin, "POST", "/api/users", `{"username":"ayse","password":"`+secret+`","role":"viewer"}`)
	var login struct {
		Token      string `json:"token"`
		MustChange bool   `json:"must_change_password"`
	}
	if err := json.Unmarshal(f.expect(200, "", "POST", "/api/auth/login", `{"username":"ayse","password":"`+secret+`"}`).Body.Bytes(), &login); err != nil || !login.MustChange {
		t.Fatalf("temporary password accepted without change: %+v %v", login, err)
	}
	f.expect(403, login.Token, "GET", "/api/devices", "")

	var id, adminID int
	f.db.QueryRow(`SELECT id FROM users WHERE username='ayse'`).Scan(&id)
	f.db.QueryRow(`SELECT id FROM users WHERE username='admin'`).Scan(&adminID)
	f.expect(200, admin, "POST", fmt.Sprintf("/api/users/%d/reset-password", id), `{"password":"baska-parola-2"}`)
	f.expect(401, login.Token, "GET", "/api/auth/me", "")
	f.expect(400, admin, "DELETE", fmt.Sprintf("/api/users/%d", adminID), "")
	other := f.session("ikinci", roleAdmin)
	f.expect(400, other, "DELETE", fmt.Sprintf("/api/users/%d", adminID), "")
	f.expect(200, admin, "DELETE", fmt.Sprintf("/api/users/%d", id), "")

	f.expect(200, admin, "PUT", "/api/settings", `{"telegram_bot_token":"cok-gizli-deger"}`)
	f.expect(400, admin, "PUT", "/api/settings", `{"cpu_alert_threshold":"101"}`)
	log := f.expect(200, admin, "GET", "/api/activity", "").Body.String()
	for _, want := range []string{"Kullanıcı eklendi", "ayse (viewer)", "Oturum açıldı", "Kullanıcı silindi", "telegram_bot_token", "reddedildi"} {
		if !strings.Contains(log, want) {
			t.Errorf("activity lacks %q", want)
		}
	}
	for _, hidden := range []string{secret, "baska-parola-2", "cok-gizli-deger"} {
		if strings.Contains(log, hidden) {
			t.Errorf("activity contains a secret: %q", hidden)
		}
	}
}

func TestBackupImportLimit(t *testing.T) {
	f := newAPIFixture(t)
	admin := f.session("admin", roleAdmin)
	bundle := func(n int) string {
		return `{"version":"1.1.0","settings":[{"key":"client_location","value":"x"}],"padding":"` + string(bytes.Repeat([]byte("a"), n)) + `"}`
	}
	f.expect(200, admin, "POST", "/api/backup/import", bundle(3<<20))
	f.expect(413, admin, "POST", "/api/backup/import", bundle(51<<20))
	if w := f.call(admin, "PUT", "/api/settings", bundle(3<<20)); w.Code < 400 {
		t.Fatalf("general limit lifted: %d", w.Code)
	}
}

func TestHeartbeatMeasurementsAndHistory(t *testing.T) {
	f := newAPIFixture(t)
	admin := f.session("admin", roleAdmin)
	// Report budgets are kept per device ID for the whole process, so use one no other test uses.
	const token = "0123456789abcdef0123456789abcdef"
	if _, err := f.db.Exec(`INSERT INTO devices(id,name,ip_address,device_type,monitoring_mode,is_agent_installed,agent_token,agent_silent) VALUES(7701,'S','192.0.2.1','linux','server',1,?,1);
 INSERT INTO system_metrics(device_id,cpu_usage_pct,recorded_at) VALUES(7701,10,datetime('now','-3 days')),(7701,30,datetime('now','-3 days','+1 seconds'))`, token); err != nil {
		t.Fatal(err)
	}
	f.expect(200, "", "POST", "/api/agent/report", `{"token":"`+token+`","hostname":"S","local_ip":"192.0.2.1","os_name":"linux","agent_version":"0.4.18","cpu_usage_pct":0,"ram_usage_pct":0,"disk_usage_pct":41.5,"temp_celsius":null,
 "disks":[{"mount":"/","used_pct":41.5,"total_bytes":1000},{"mount":"/data","used_pct":120,"total_bytes":1000}]}`)
	var cpu, ram, disk, temp sql.NullFloat64
	if err := f.db.QueryRow(`SELECT cpu_usage_pct,ram_usage_pct,disk_usage_pct,temperature_celsius FROM system_metrics ORDER BY id DESC LIMIT 1`).Scan(&cpu, &ram, &disk, &temp); err != nil {
		t.Fatal(err)
	}
	if !cpu.Valid || cpu.Float64 != 0 || ram.Valid || disk.Float64 != 41.5 || temp.Valid {
		t.Fatalf("stored cpu=%v ram=%v disk=%v temp=%v", cpu, ram, disk, temp)
	}
	devices := f.expect(200, admin, "GET", "/api/devices", "").Body.String()
	if !strings.Contains(devices, `"mount":"/"`) || strings.Contains(devices, "/data") || strings.Contains(devices, "agent_silent") {
		t.Fatalf("inventory: %s", devices)
	}
	var history struct {
		Metrics []struct {
			CPU *float64 `json:"cpu"`
			RAM *float64 `json:"ram"`
		} `json:"metrics"`
	}
	if err := json.Unmarshal(f.expect(200, admin, "GET", "/api/devices/7701/telemetry?hours=168", "").Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Metrics) != 2 || history.Metrics[0].RAM != nil || *history.Metrics[1].CPU != 20 {
		t.Fatalf("history=%+v", history)
	}
	if err := json.Unmarshal(f.expect(200, admin, "GET", "/api/devices/7701/telemetry?hours=24", "").Body.Bytes(), &history); err != nil || len(history.Metrics) != 1 {
		t.Fatalf("24h history=%+v", history)
	}
	f.expect(400, admin, "GET", "/api/devices/7701/telemetry?hours=9000", "")

	f.expect(200, "", "POST", "/api/agent/report", `{"token":"`+token+`","hostname":"S","is_shutting_down":true}`)
	f.expect(200, "", "POST", "/api/agent/report", `{"token":"`+token+`","hostname":"S","is_shutting_down":true}`)
	var open int
	f.db.QueryRow(`SELECT COUNT(*) FROM downtime_incidents WHERE resolved_at IS NULL`).Scan(&open)
	if open != 1 {
		t.Fatalf("repeated shutdown notice opened %d incidents", open)
	}
}
