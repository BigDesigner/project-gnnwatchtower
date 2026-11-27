# Implementation Plan: CORS Hardening and SQLite Single-Writer Serialization

## Overview
This plan addresses the two defense-in-depth security findings identified in the `45817bc` security audit:
1. **CORS Security Hardening:** Restricting permissive wildcard CORS (`AllowAllOrigins = true`) in `backend/internal/api/router.go` to same-origin and verified local loopback origins.
2. **SQLite Single-Writer Guard:** Serializing write operations (`INSERT`, `UPDATE`, `DELETE`) via an application-level mutex in `backend/internal/database/db.go` to eliminate driver contention under concurrent agent telemetry reporting surges, while preserving the 25-connection pool for concurrent reads.

---

## Proposed Changes

### 1. CORS Hardening
- **Target File:** `backend/internal/api/router.go`
- **Goal:** Replace `corsConfig.AllowAllOrigins = true` with a robust, context-aware origin validation middleware.
- **Architectural & Pre-Mortem Hardening:**
  - *Identified Risk (Port/Host Mismatch):* Using a static `corsConfig.AllowOriginFunc(origin)` without access to the incoming request context would break legitimate operator access if the appliance is accessed via customer LAN IP (e.g. `192.0.2.13:3800`) or customer intranet FQDN.
  - *Hardened Implementation:* Implement a native Gin CORS middleware (`CORSMiddleware()`) that reads `c.GetHeader("Origin")` and `c.Request.Host`:
    1. Parse incoming `Origin` URL safely; fail closed on parsing errors.
    2. Allow if origin matches local loopback (`localhost`, `127.0.0.1`, `::1` on any port) for local dev/tooling.
    3. Allow if origin host (`u.Host`) strictly matches the request's own host (`c.Request.Host`), ensuring full compatibility when accessed via IP or custom domain without opening to external origins.
    4. If origin does not match (e.g., untrusted third-party site `https://evil.com`), do NOT emit `Access-Control-Allow-Origin`, preventing cross-origin intranet enumeration.
    5. Handle preflight `OPTIONS` requests immediately with status 204.
    6. Retain allowed headers (`Origin`, `Content-Type`, `Accept`, `Authorization`, `X-Agent-Token`, `X-Enrollment-Key`) and methods (`GET`, `POST`, `PUT`, `DELETE`, `OPTIONS`).

### 2. SQLite Single-Writer Serialization Guard
- **Target File:** `backend/internal/database/db.go`
- **Goal:** Implement thread-safe write serialization without reducing the 25-connection read pool or causing nested query deadlocks.
- **Architectural & Pre-Mortem Hardening:**
  - *Identified Risk (Non-Reentrant Mutex Deadlock):* `sync.Mutex` in Go is non-reentrant. If a function holding `WriteLock` calls another function that also attempts to acquire `WriteLock`, the thread will deadlock.
  - *Identified Risk (Lock Inversion & High Latency):* Holding `WriteLock` across network I/O, sleep delays, or alert dispatches would block all database writes across the appliance.
  - *Hardened Implementation:*
    1. Define package-level `var WriteLock sync.Mutex` in `backend/internal/database/db.go`.
    2. Expose `WithWriteLock(fn func() error) error` helper ensuring strict `defer WriteLock.Unlock()`.
    3. Rule: `WithWriteLock` MUST strictly wrap database write statements and transactions ONLY. Network probes, external HTTP dispatches, and long calculations must execute strictly outside the lock.
    4. Rule: Never nest calls to `WithWriteLock`.
    5. Maintain `db.SetMaxOpenConns(25)` with existing DSN `_pragma=busy_timeout(10000)` and `journal_mode(WAL)` for concurrent non-blocking reads.

---

## Verification Strategy
1. **Unit & Integration Tests:**
   - Execute `go test -v ./internal/api/...` to verify router and CORS behavior.
   - Execute `go test -v ./internal/database/...` to verify database operations.
   - Execute `go test -v ./internal/incident/...` and `go test -v ./internal/monitor/...` to ensure all existing test suites pass.
2. **CORS Verification:**
   - Preflight `OPTIONS` check with matching host `https://192.0.2.13:3800` -> Expect 204 with `Access-Control-Allow-Origin: https://192.0.2.13:3800`.
   - Preflight `OPTIONS` check with untrusted origin `https://attacker.com` -> Expect no `Access-Control-Allow-Origin` header.
3. **Concurrency & Anti-Deadlock Verification:**
   - Simulate parallel write transactions to verify zero `SQLITE_BUSY` errors and clean serialization.

---

## Rollback & Fallback Plan
- If CORS changes cause unexpected origin rejections in edge network topologies, fallback is an immediate one-line patch restoring `corsConfig.AllowAllOrigins = true` while logging anomalous `Origin` headers for analysis.
- If `WithWriteLock` introduces lock contention, write transactions naturally revert to SQLite's built-in 10-second `busy_timeout` queueing without database schema or data alterations.

---

### Audit Notes
- **Auditor:** Sentinel Plan Auditor (Senior Architect Review)
- **Status:** Hardened & Approved for Execution (Awaiting Operator Consent)
- **Corrections Applied During Audit:**
  1. *CORS Dynamic Host Binding:* Corrected the plan from static `corsConfig.AllowOriginFunc` (which lacks request context) to context-aware `CORSMiddleware`, preventing breakage when accessed via LAN IP or intranet domain.
  2. *Lock Reentrancy & Boundary Guard:* Added explicit architectural constraints prohibiting nested `WithWriteLock` invocations and forbidding lock retention across outbound network calls or notification dispatches.
  3. *Rollback Path Definition:* Formulated explicit zero-migration rollback mechanisms for both components.
