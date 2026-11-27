package api

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/models"
)

func TestSecurityHeadersAndHostRedirectGuard(t *testing.T) {
	router := SetupRouter(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}})

	// 1. HTTPS response carries security headers including HSTS
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.TLS = &tls.ConnectionState{}
	req.Host = "192.0.2.13:3800"
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	for k, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "no-referrer",
		"Strict-Transport-Security": "max-age=31536000",
	} {
		if got := w.Header().Get(k); got != want {
			t.Fatalf("header %s = %q, want %q", k, got, want)
		}
	}

	// 2. Malicious Host header on HTTP redirect is rejected with 400
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Host = "evil.com/injected@192.0.2.13"
	router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on unsafe redirect Host, got %d", w2.Code)
	}
}

func TestProtectedSettingsAndDownloadPlatformValidation(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, _ = db.Exec(`INSERT OR REPLACE INTO system_settings(key, value) VALUES('agent_update_public_key', 'original-key')`)

	const sess = "hardening-test-session"
	sessionsMu.Lock()
	activeSessions[sess] = sessionInfo{Username: "admin", Role: "admin", ExpiresAt: time.Now().Add(time.Hour)}
	sessionsMu.Unlock()
	defer func() { sessionsMu.Lock(); delete(activeSessions, sess); sessionsMu.Unlock() }()

	router := SetupRouter(nil)
	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.TLS = &tls.ConnectionState{}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+sess)
		router.ServeHTTP(w, req)
		return w
	}

	// Reject unsupported agent download platform
	if w := doReq("GET", "/api/agent/download/darwin", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported platform, got %d", w.Code)
	}

	// Reject invalid default_gateway
	if w := doReq("PUT", "/api/settings", `{"default_gateway":"not-an-ip"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid gateway, got %d", w.Code)
	}

	// Reject out-of-range power_outage_threshold_count
	if w := doReq("PUT", "/api/settings", `{"power_outage_threshold_count":"1"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for threshold < 2, got %d", w.Code)
	}

	// Protected cryptographic key cannot be overwritten via UpdateSettings
	if w := doReq("PUT", "/api/settings", `{"agent_update_public_key":"attacker-key","power_outage_threshold_count":"5"}`); w.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid settings update, got %d: %s", w.Code, w.Body.String())
	}
	var storedPub, storedThresh string
	_ = db.QueryRow("SELECT value FROM system_settings WHERE key='agent_update_public_key'").Scan(&storedPub)
	_ = db.QueryRow("SELECT value FROM system_settings WHERE key='power_outage_threshold_count'").Scan(&storedThresh)
	if storedPub != "original-key" {
		t.Fatalf("protected key was overwritten: %q", storedPub)
	}
	if storedThresh != "5" {
		t.Fatalf("expected threshold 5, got %q", storedThresh)
	}
}

func TestAgentUpgradeStateTransitionsStopRetryLoop(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const tok = "0123456789abcdef0123456789abcdef"
	_, err = db.Exec(`INSERT INTO devices(name,ip_address,device_type,monitoring_mode,is_agent_installed,agent_token,agent_upgrade_status,agent_upgrade_target) VALUES('WinSrv','192.0.2.50','windows','server',1,?,'pending','0.4.14')`, tok)
	if err != nil {
		t.Fatal(err)
	}

	router := SetupRouter(nil)
	heartbeat := func(status, errMsg, ver string) models.AgentUpgradeInstruction {
		payload, _ := json.Marshal(models.AgentReport{
			Token: tok, Hostname: "WinSrv", LocalIP: "192.0.2.50", OSName: "windows",
			AgentVersion: ver, UpgradeStatus: status, UpgradeError: errMsg,
		})
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/agent/report", bytes.NewReader(payload))
		req.TLS = &tls.ConnectionState{}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Agent-Token", tok)
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("heartbeat status=%d body=%s", w.Code, w.Body.String())
		}
		var out models.AgentUpgradeInstruction
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 1. Agent enters 'downloading' from 'pending' -> DB transitions out of 'pending'
	resp := heartbeat("downloading", "", "0.4.13")
	if resp.Action != "none" {
		t.Fatalf("expected action=none once downloading, got %s", resp.Action)
	}

	// 2. Agent reports 'failed' -> DB records failure and does NOT re-dispatch upgrade
	resp = heartbeat("failed", "Swap error: locked", "0.4.13")
	if resp.Action != "none" {
		t.Fatalf("expected action=none after failure, got %s", resp.Action)
	}
	var dbStat, dbErr string
	_ = db.QueryRow("SELECT agent_upgrade_status, agent_upgrade_error FROM devices WHERE agent_token=?", tok).Scan(&dbStat, &dbErr)
	if dbStat != "failed" || dbErr != "Swap error: locked" {
		t.Fatalf("upgrade failure not recorded: status=%q err=%q", dbStat, dbErr)
	}

	// 3. Re-queue pending, then agent reports new target version -> must NOT re-dispatch upgrade on same heartbeat
	_, _ = db.Exec("UPDATE devices SET agent_upgrade_status='pending', agent_upgrade_target='0.4.14' WHERE agent_token=?", tok)
	resp = heartbeat("success", "", "0.4.14")
	if resp.Action != "none" {
		t.Fatalf("expected action=none on upgrade completion, got %s", resp.Action)
	}
}

func TestVersionCachingAndSelectiveAgentUpgrade(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, _ = db.Exec(`INSERT OR REPLACE INTO system_settings(key, value) VALUES('agent_latest_version', '0.4.14')`)
	_, err = db.Exec(`INSERT INTO devices(name,ip_address,device_type,monitoring_mode,is_agent_installed,agent_token,agent_version,agent_upgrade_status) VALUES('UpToDate','192.0.2.61','linux','server',1,'tok-uptodate-1','0.4.14','none')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO devices(name,ip_address,device_type,monitoring_mode,is_agent_installed,agent_token,agent_version,agent_upgrade_status) VALUES('Outdated','192.0.2.62','windows','server',1,'tok-outdated-1','0.4.11','none')`)
	if err != nil {
		t.Fatal(err)
	}

	const sess = "version-test-session"
	sessionsMu.Lock()
	activeSessions[sess] = sessionInfo{Username: "admin", Role: "admin", ExpiresAt: time.Now().Add(time.Hour)}
	sessionsMu.Unlock()
	defer func() { sessionsMu.Lock(); delete(activeSessions, sess); sessionsMu.Unlock() }()

	router := SetupRouter(fstest.MapFS{
		"index.html":             &fstest.MapFile{Data: []byte("<html>ok</html>")},
		"assets/index-abc123.js": &fstest.MapFile{Data: []byte("console.log('ok')")},
	})
	doReq := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		req.TLS = &tls.ConnectionState{}
		req.Header.Set("Authorization", "Bearer "+sess)
		router.ServeHTTP(w, req)
		return w
	}

	// 1. index.html and SPA fallback must never be cached; hashed assets are immutable
	if w := doReq("GET", "/"); !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("expected no-store Cache-Control on /, got %q", w.Header().Get("Cache-Control"))
	}
	if w := doReq("GET", "/devices"); !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("expected no-store Cache-Control on SPA fallback, got %q", w.Header().Get("Cache-Control"))
	}
	if w := doReq("GET", "/assets/index-abc123.js"); !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("expected immutable Cache-Control on hashed asset, got %q", w.Header().Get("Cache-Control"))
	}

	// 2. Dashboard stats expose live server_version and latest_agent_version
	wStats := doReq("GET", "/api/dashboard/stats")
	if wStats.Code != http.StatusOK {
		t.Fatalf("stats status=%d", wStats.Code)
	}
	var statsBody map[string]any
	if err := json.Unmarshal(wStats.Body.Bytes(), &statsBody); err != nil {
		t.Fatal(err)
	}
	if statsBody["server_version"] == "" || statsBody["latest_agent_version"] != "0.4.14" {
		t.Fatalf("unexpected version fields in dashboard stats: %+v", statsBody)
	}

	// 3. Single upgrade on already up-to-date agent does NOT queue pending
	var upToDateID int
	_ = db.QueryRow("SELECT id FROM devices WHERE name='UpToDate'").Scan(&upToDateID)
	wSingle := doReq("POST", "/api/agent/1/upgrade")
	if upToDateID != 1 {
		t.Fatalf("unexpected fixture id %d", upToDateID)
	}
	if wSingle.Code != http.StatusOK {
		t.Fatalf("single upgrade status=%d body=%s", wSingle.Code, wSingle.Body.String())
	}
	var singleResp map[string]any
	_ = json.Unmarshal(wSingle.Body.Bytes(), &singleResp)
	if singleResp["already_up_to_date"] != true {
		t.Fatalf("expected already_up_to_date=true, got %+v", singleResp)
	}
	var statusUpToDate string
	_ = db.QueryRow("SELECT agent_upgrade_status FROM devices WHERE name='UpToDate'").Scan(&statusUpToDate)
	if statusUpToDate != "none" {
		t.Fatalf("up-to-date agent should remain 'none', got %q", statusUpToDate)
	}

	// 4. Bulk upgrade queues ONLY outdated agents (Outdated=pending, UpToDate=none)
	wAll := doReq("POST", "/api/agent/upgrade-all")
	if wAll.Code != http.StatusOK {
		t.Fatalf("upgrade-all status=%d body=%s", wAll.Code, wAll.Body.String())
	}
	var allResp map[string]any
	_ = json.Unmarshal(wAll.Body.Bytes(), &allResp)
	if allResp["queued_count"] != float64(1) {
		t.Fatalf("expected queued_count=1, got %+v", allResp)
	}
	var statusOutdated string
	_ = db.QueryRow("SELECT agent_upgrade_status FROM devices WHERE name='UpToDate'").Scan(&statusUpToDate)
	_ = db.QueryRow("SELECT agent_upgrade_status FROM devices WHERE name='Outdated'").Scan(&statusOutdated)
	if statusUpToDate != "none" || statusOutdated != "pending" {
		t.Fatalf("expected UpToDate=none, Outdated=pending; got %q, %q", statusUpToDate, statusOutdated)
	}
}
