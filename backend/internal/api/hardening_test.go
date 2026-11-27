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
