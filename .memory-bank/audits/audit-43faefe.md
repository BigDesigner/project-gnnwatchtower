# Security Audit Report: 43faefe

- **Audited Commit:** `43faefe` (`main`)
- **Audit Date:** 2026-10-16
- **Audit Scope:** Full repository static security inspection (Go Backend, Windows/Linux Agent, Vue 3 SPA Dashboard, Deployment & Installer Manifests) against `.specs/boundary-conditions.md` and Sentinel 27-point vulnerability catalog
- **Operation Mode:** Report-Only (Zero application source files modified)

---

## Vulnerability Dashboard

| Severity | Count | Classes Detected |
|---|---|---|
| **Critical** | 0 | None detected |
| **High** | 0 | None detected |
| **Medium** | 3 | Trust Bootstrap / Transport Security (`TOFU` Signer Key over HTTP), Uncached Egress / Missing Alert Cooldown & 429 Backoff (Rule 38), SQLite Single-Writer Pool Deviation |
| **Low** | 2 | Over-Privileged Container Capabilities & Unused Env Secret (`NET_ADMIN` / `root`), Metadata Drift / Hardcoded Version Strings (Rule 23) |

---

## Detailed Vulnerability Inventory

### 1. Initial Trust Bootstrap & Optional HTTPS for Agent Update Signer (TOFU Risk)
- **Severity:** Medium
- **Location:** `backend/cmd/agent/main.go#L288-L325`, `backend/internal/api/router.go#L56`
- **Description:** While the agent enforces SHA-256 and Ed25519 signature verification before applying binary upgrades, `AGENT_REQUIRE_HTTPS` is opt-in and `GET /api/agent/signer-key` exposes the Ed25519 public key without authentication. When an agent is deployed over plain HTTP without a pre-pinned public key, it acquires the signer key on first contact (Trust On First Use). Under Boundary Condition 0 (No Additional Attack Surface), an active LAN adversary on an unencrypted segment could intercept initial enrollment or key discovery.
- **Remediation:** Pre-embed the appliance's Ed25519 public key directly inside the authenticated install script generators (`/api/agent/install/linux` and `/api/agent/install/windows`) and enable TLS by default on the appliance.
- **Code Snippet:**
```go
// backend/internal/api/router.go
api.GET("/agent/download/:platform", DownloadAgentBinary)
api.GET("/agent/signer-key", GetAgentSignerKey)
```

---

### 2. Uncached Egress & Missing Notification Cooldown / HTTP 429 Backoff (Rule 38 & Boundary Condition 5)
- **Severity:** Medium
- **Location:** `backend/internal/incident/classifier.go#L306-L375`
- **Description:** Boundary Condition 5 requires a 3-minute notification debounce cooldown for flapping hosts, alert consolidation when >= 3 devices go offline simultaneously, and graceful HTTP 429 rate-limit handling. Currently, `DispatchAlert` immediately spawns outbound HTTP requests to Brevo, Telegram, and Discord/Slack on every state transition without a per-device cooldown tracker or HTTP 429 `Retry-After` backoff.
- **Remediation:** Maintain an in-memory per-device cooldown map (`map[string]time.Time` guarded by `sync.Mutex`) enforcing the 3-minute suppression window, hold individual `DOWNTIME` dispatches briefly to allow `EvaluateSimultaneousOutages` consolidation, and honor HTTP 429 `Retry-After` headers in `SendTelegram`, `SendDiscord`, and `SendBrevoEmail`.
- **Code Snippet:**
```go
func DispatchAlert(deviceName, ip, alertType, detail string) {
	if database.DB == nil {
		return
	}
	timestamp := time.Now().Format("2006-01-02 15:04:05")
	settings := getAlertSettings()
	// Dispatches immediately without 3-minute per-host cooldown check or 429 backoff
```

---

### 3. Database Concurrency: Connection Pool Size vs. Single-Writer Constraint
- **Severity:** Medium
- **Location:** `backend/internal/database/db.go#L58-L62`
- **Description:** Boundary Condition 3 specifies `db.SetMaxOpenConns(1)` for pure-Go SQLite (`modernc.org/sqlite`) write operations to eliminate lock contention. `InitDB` currently sets `db.SetMaxOpenConns(25)`. Although `PRAGMA journal_mode = WAL` and `PRAGMA busy_timeout = 10000` serialize concurrent writers up to 10 seconds, burst writes from simultaneous agent heartbeats and poller transactions can still contend on the single SQLite writer lock.
- **Remediation:** Separate read and write database handles (with `writeDB.SetMaxOpenConns(1)` and `readDB.SetMaxOpenConns(25)`) or serialize write transactions through a dedicated writer queue.
- **Code Snippet:**
```go
	// WAL mode enables concurrent readers while writers wait with busy_timeout.
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
```

---

### 4. Deployment Privileges: Unnecessary Container Capabilities (`NET_ADMIN`) & Unused Default Secret
- **Severity:** Low
- **Location:** `docker-compose.yml#L16-L23`, `install.sh#L140`
- **Description:** `docker-compose.yml` grants both `NET_RAW` and `NET_ADMIN` capabilities to the container and defines an unused `JWT_SECRET` environment variable with a static fallback (`gnnwatchtower_secure_jwt_token_2026`). Additionally, `install.sh` runs the service as `User=root`. Because `ProbeICMP` executes the standard OS `ping` utility and does not modify network interfaces or routing tables, `NET_ADMIN` is unnecessary and expands the blast radius of a container compromise under Boundary Condition 0.
- **Remediation:** Drop `NET_ADMIN` and remove the unused `JWT_SECRET` variable from `docker-compose.yml`; run the service under a dedicated unprivileged user (`gnnwatchtower`).
- **Code Snippet:**
```yaml
    cap_add:
      - NET_RAW
      - NET_ADMIN
    environment:
      SERVER_PORT: 3800
      GIN_MODE: release
      JWT_SECRET: ${JWT_SECRET:-gnnwatchtower_secure_jwt_token_2026}
```

---

### 5. Metadata Drift & Hardcoded Version Duplication (Rule 23)
- **Severity:** Low
- **Location:** `VERSION`, `backend/internal/version/version.go#L6`, `frontend/src/version.js#L1`, `frontend/package.json#L4`, `backend/internal/database/db.go#L97`
- **Description:** Rule 23 flags version metadata duplicated as hardcoded literals across multiple backend and frontend files instead of deriving from a single canonical source at build time, which previously required manual synchronization in commit `2335495`.
- **Remediation:** Read or embed the root `VERSION` file at compile/bundle time (`//go:embed` or `-ldflags` for Go, Vite `define` for Vue) and align the SQL schema default column metadata.
- **Code Snippet:**
```go
// backend/internal/version/version.go
const Current = "0.4.11"
```

---

## Project Boundary Conditions Audit

- **Rule 0 (Governing Golden Rule: No Additional Attack Surface):** **PARTIAL (ADVISORY)** - Network discovery (`scan_subnet` / active port scanning) is retired, ICMP targets are strictly isolated from TCP/HTTP/agent probes, and no disabled customer services (SNMP/SSH/Redfish/IPMI) are activated. However, container `NET_ADMIN` capability, `root` service execution in `install.sh`, and optional TLS during initial agent key bootstrap remain open hardening items documented in `attack-surface-policy-review-2026-10-16.md`.
- **Rule 1 (Public Repository Zero-Leak Invariant):** **OK** - `.env`, `data/`, `backups/`, `*.db`, and `*.key` are barred via `.gitignore`. Git working tree and commit `43faefe` contain zero leaked credentials, tokens, or SQLite databases.
- **Rule 2 (Input Validation and Network Security):** **OK** - Discovery/CIDR scanning is retired (`backend/internal/database/monitoring.go`). `ValidIP` rejects unspecified, multicast, broadcast, and link-local addresses (`backend/internal/models/monitoring.go#L41-L44`). `ProbeICMP` validates IP literals before invoking OS `ping` with serialized execution (`pingMu`) and bounded 20-worker concurrency (`poller.go#L96`). Website checks block loopback, link-local (`169.254.0.0/16`), and cloud metadata hosts across redirects (`poller.go#L256-L311`). Port ranges are strictly validated (`1..65535`).
- **Rule 3 (Database Concurrency & SQLite WAL Safety):** **PARTIAL (WARNING)** - Pure Go SQLite (`modernc.org/sqlite`), WAL pragma, `busy_timeout = 10000`, `synchronous = NORMAL`, and transactional cascading deletes (`handlers.go#L192-L198`) are properly enforced. However, `db.SetMaxOpenConns(25)` deviates from the strict single-writer `SetMaxOpenConns(1)` specification.
- **Rule 4 (Authentication, Session & Access Boundaries):** **OK** - Passwords use `bcrypt` (cost 12, 72-byte ceiling enforced) with transparent legacy hash migration (`db.go#L266-L287`). Session tokens are 24-byte `crypto/rand` hex strings; agent tokens are 48-byte `crypto/rand` hex strings compared via `subtle.ConstantTimeCompare` (`handlers.go#L884`). Per-IP and per-username login rate limiting (`auth.go#L80-L103`) and mandatory initial password change (`must_change_password`) are enforced. All management routes sit behind `AuthMiddleware()`.
- **Rule 5 (Alert Egress Throttling & Outbound Cooldown Guard):** **VIOLATION (MEDIUM)** - While `EvaluateSimultaneousOutages` classifies >= 3 simultaneous failures within 60 seconds as `power_outage` (`classifier.go#L19-L52`), `DispatchAlert` does not enforce the 3-minute per-host debounce cooldown or HTTP 429 exponential backoff.
- **Rule 6 (Frontend UI Declarative DOM Construction):** **OK** - Zero occurrences of `v-html`, `innerHTML`, `insertAdjacentHTML`, or `eval()` exist across `frontend/src/`. All alert payloads use `html.EscapeString` prior to Telegram/Brevo HTML formatting.
- **Rule 7 (Supporting Data Veracity and Anti-Mocking Contract):** **OK** - All dashboard metrics, ping RTT values (`parseRTT` rejects synthetic `time<1ms`), and device states are grounded in authentic database and probe observations; unmeasured states render explicit unavailable labels (`—` / `Ölçülmedi`).
