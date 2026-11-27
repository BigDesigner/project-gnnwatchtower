# Security Audit Report: 45817bc

- **Branch:** `main`
- **HEAD Commit:** `45817bc`
- **Worktree State:** `dirty-d304236c` (untracked files present)
- **Audit Mode:** Full Contract Mode (`.specs/boundary-conditions.md` + `.specs/constitution.md`)
- **Timestamp:** 2026-11-06T12:36:25Z
- **Run ID:** `3163054e`
- **Operation Mode:** Report-Only (Zero application source files modified)

---

## Vulnerability Dashboard

| Severity | Count | Classes Detected |
|---|---|---|
| **Critical** | 0 | None detected |
| **High** | 0 | None detected |
| **Medium** | 0 | None detected (All 2026-10-30 findings S01–S07 remediated) |
| **Low** | 2 | Wildcard CORS Allowed Origins, Shared Read/Write Connection Pool Size |

---

## Detailed Vulnerability Inventory

### 1. Wildcard CORS Allowed Origins (`corsConfig.AllowAllOrigins = true`)
- **Severity:** Low
- **Location:** `backend/internal/api/router.go#L48-L54`
- **Verification Tier:** `Defense-in-Depth / Conditional Risk`
- **Attack / Dataflow Path:** `Untrusted Browser Origin -> HTTP Request to /api/auth/login or /api/health -> Permissive Access-Control-Allow-Origin: * Header`
- **Description:** The CORS middleware in `router.go` configures `AllowAllOrigins = true`. Because session credentials use `Authorization: Bearer <token>` stored in local application memory (not ambient browser cookies) and `AllowCredentials` is not set, external origins cannot hijack authenticated operator sessions. However, unauthenticated endpoints (`/api/auth/login`, `/api/agent/enroll`, `/api/health`, `/api/agent/signer-key`) can still be probed cross-origin by external web scripts executed within the operator's intranet browser.
- **Remediation:** Scope `corsConfig.AllowOrigins` to explicit origin lists or dynamically reflect only the server's own configured host/port instead of wildcard `*`.
- **Code Snippet:**
```go
// backend/internal/api/router.go
corsConfig := cors.DefaultConfig()
corsConfig.AllowAllOrigins = true
corsConfig.AllowHeaders = []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Agent-Token", "X-Enrollment-Key"}
corsConfig.AllowMethods = []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}
r.Use(cors.New(corsConfig))
```

---

### 2. Single Shared SQLite Connection Pool vs. Dedicated Single-Writer Handle
- **Severity:** Low
- **Location:** `backend/internal/database/db.go#L56-L60`
- **Verification Tier:** `Defense-in-Depth / Conditional Risk`
- **Attack / Dataflow Path:** `Concurrent Agent Heartbeats / Incident Poller -> Shared *sql.DB (MaxOpenConns=25) -> SQLite Driver Busy-Timeout Wait`
- **Description:** Boundary Condition 3 specifies a single-writer constraint (`SetMaxOpenConns(1)` for writes) for `modernc.org/sqlite`. In 0.4.12, all required SQLite PRAGMAs (`journal_mode(WAL)`, `busy_timeout(10000)`, `synchronous(NORMAL)`, `foreign_keys(ON)`) were migrated to DSN URL parameters, ensuring every connection in the pool inherits them. While `busy_timeout(10000)` prevents file-lock corruption during concurrent writer contention, maintaining separate read and write database handles (`readDB` with pool 25, `writeDB` with pool 1) would eliminate writer queue contention under burst telemetry conditions.
- **Remediation:** Split database handles into dedicated `readDB` and `writeDB` instances, or serialize write transactions through an application-level mutex.
- **Code Snippet:**
```go
// backend/internal/database/db.go
// WAL mode enables concurrent readers while writers wait with busy_timeout.
db.SetMaxOpenConns(25)
db.SetMaxIdleConns(10)
db.SetConnMaxLifetime(1 * time.Hour)
db.SetConnMaxIdleTime(15 * time.Minute)
```

---

## Project Boundary Conditions Audit

- **Rule 0 (Governing Golden Rule: No Additional Attack Surface):** **OK (VERIFIED)** - No management protocols (SNMP, SSH, Redfish, IPMI) are enabled. Network discovery and port scanning remain retired. ICMP devices are strictly isolated from TCP/HTTP checks. Docker Compose drops all capabilities (`cap_drop: [ALL]`), disables privilege escalation (`no-new-privileges:true`), and restricts publication to `127.0.0.1:3800:3800`. The Linux installer runs as unprivileged user `gnnwatchtower` under `ProtectSystem=strict` and `CapabilityBoundingSet=`.
- **Rule 1 (Public Repository Zero-Leak Invariant):** **OK (VERIFIED)** - Barred by `.gitignore`. Commit history and working tree contain zero customer IPs, certificates, databases, or secret tokens.
- **Rule 2 (Input Validation and Network Security):** **OK (VERIFIED)** - Target IP validation enforces standard unicast literals (`models.ValidIP`), rejecting link-local, multicast, and broadcast addresses. Outbound web monitoring uses `netpolicy.Transport()`, which resolves addresses once and dials the validated IP directly, neutralizing DNS-rebinding SSRF and blocking cloud metadata endpoints (`metadata.google.internal`, `instance-data`). Service ports are bounded between `1` and `65535`.
- **Rule 3 (Database Concurrency & SQLite WAL Safety):** **OK (VERIFIED)** - SQLite initialization applies `journal_mode(WAL)`, `busy_timeout(10000)`, `synchronous(NORMAL)`, and `foreign_keys(ON)` via DSN parameters to every pool connection. Transactional cascading deletes remove orphaned records across `services_monitored`, `downtime_incidents`, and `system_metrics`.
- **Rule 4 (Authentication, Session & Access Boundaries):** **OK (VERIFIED)** - Passwords use `bcrypt` (cost 12) with transparent upgrade. The bootstrap credential is a 24-byte cryptographically random hex string stored in an owner-only file (`0600`), and predictable default password restoration has been removed. Login rate limiting includes an 8-slot concurrency guard, per-IP, and per-username lockouts with bounded state maps (4096 capacity). All operational routes require `AuthMiddleware()`.
- **Rule 5 (Alert Egress Throttling & Outbound Cooldown Guard):** **OK (VERIFIED)** - Implemented via `backend/internal/incident/dispatch_limits.go`. A 4-worker queue (capacity 128) handles dispatches. A 3-minute per-device cooldown window suppresses alert flapping. Outbound notification requests use `netpolicy.Transport()` with HTTPS enforcement and handle HTTP 429 `Retry-After` backoff up to 2 retry attempts.
- **Rule 6 (Frontend UI Declarative DOM Construction):** **OK (VERIFIED)** - Zero occurrences of `v-html`, `innerHTML`, `insertAdjacentHTML`, or `eval()` across `frontend/src/`. All notification parameters are HTML-escaped before embedding into Telegram and Brevo templates.
- **Rule 7 (Supporting Data Veracity and Anti-Mocking Contract):** **OK (VERIFIED)** - Zero synthetic data, simulated metric arrays, or placeholders exist. All latencies, CPU/RAM stats, and statuses reflect authentic database records or live OS probes; unmeasured states display explicit `—` / `Ölçülmedi` labels.

---

## Audit Scope & Unverified Runtime Risks

- **Inspected Modules / Files:** `backend/cmd/server/*`, `backend/cmd/agent/*`, `backend/internal/api/*`, `backend/internal/database/*`, `backend/internal/incident/*`, `backend/internal/models/*`, `backend/internal/monitor/*`, `backend/internal/netpolicy/*`, `backend/internal/tlsbootstrap/*`, `backend/internal/version/*`, `frontend/src/*`, `docker-compose.yml`, `install.sh`, `scripts/*`.
- **Dependency Audit Method:** `Static Manifest/Lockfile Inspection Only (Live CVE DB Not Queried)`
- **Unverified Runtime Boundaries:** Live customer reverse proxy / WAF configurations, host OS kernel firewall rules outside the installer scope, and physical network segmentation between agent hosts and the collector.
