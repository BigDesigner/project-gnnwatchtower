# Security Audit Report: 3e2d2d9

- Timestamp: 2026-12-04 17:02:30 Europe/Istanbul (2026-12-04).
- Branch: main; HEAD Commit: 3e2d2d97870f5eb5b05942728ff9dcb2a15303f9; application version: 0.4.17.
- Worktree State before report creation: clean; statehash8: 75a11da4.
- Inspected File Manifest Digest (SHA-256): 9387caa845e6dbd1189cd5955ca89dd2b6a3c1a5603f8409b12b900e9f111d69; 97 files included in the scoped manifest/pattern scan. Individual high-risk paths were traced manually as described below; inclusion is not a claim of exhaustive line-by-line proof for every file.
- Run ID: 342c1607; Audit Mode: Full Contract.
- Report-only: no source, dependency manifest/lock, container, database, credential, firewall or deployment changes. No commit/push. No destructive or live customer probes, exploitation or application test suite execution.
- Language: saved English to honor repository documentation rules; user-facing summary is Turkish.
- Session file parses correctly but remains stale (October session and earlier commit/sprint); actual Git evidence above takes precedence. No session repair was performed.

## Vulnerability Dashboard

| Severity | Count | Classes detected |
| --- | ---: | --- |
| Critical | 0 confirmed in this scope | No claim of absence outside scope |
| High | 1 accepted risk | A01 predictable bootstrap credentials, explicitly selected by operator |
| Medium | 3 actionable | A02 conditional dependency exposure; A03 ingestion resource quotas; A04 redirect destination scope |
| Low | 2 actionable | A05 update stream resource bound; A06 missing aggregate alert suppression |

Five actionable findings plus one accepted high-risk decision. Upstream package advisory severity is recorded separately from application reachability. No newly confirmed unauthenticated production RCE or authentication bypass was established; this is not a security certification.

## Detailed Vulnerability Inventory

### A01 — Predictable first privileged account (accepted risk)
- Severity: High; disposition: explicitly accepted in the operator revision dated 2026-12-04 in .specs/boundary-conditions.md. Not a remediated vulnerability and not a new refusal to honor the chosen behavior.
- Verification Tier: Confirmed Exploit Path (static path; no exploitation performed).
- Location: backend/internal/database/db.go:242-256; backend/internal/api/auth.go Login and ChangePassword; backend/internal/api/router.go public login and protected change-password route.
- Attack / Dataflow Path: reachable fresh deployment -> POST /api/auth/login with known default -> limited session -> POST /api/auth/change-password with known current password -> privileged operator access.
- Guard verification: mandatory password change blocks general API access before setup and existing account passwords are preserved across updates. Neither guard establishes the identity of the first person who changes the known password. TLS protects transport, not the onboarding race.
- Code Snippet: `HashPassword("admin")`; insert sets `must_change_password=1`.
- Remediation/operation: complete onboarding before admitting untrusted sources. A random/locally issued initial secret would remove the known-default race, but the operator deliberately chose otherwise. Do not silently reset existing accounts.

### A02 — Advisory-affected dependencies; runtime and development reachability differ
- Severity: Medium for this application review; several upstream advisories are High. Conditional, not established production compromise.
- Verification Tier: Defense-in-Depth / Conditional Risk.
- Location: frontend/package-lock.json (vite 5.4.21, esbuild 0.21.5, postcss-selector-parser 6.1.4, follow-redirects 1.16.1); frontend/package.json; frontend/src/services/api.js; Dockerfile; backend/go.mod.
- Attack / Dataflow Path: developer runs Vite/open-in-editor/dev middleware -> attacker-controlled dev request or editor path -> advisory-specific disclosure/execution; or external Node consumers use Axios's affected redirect adapter. The shipped production path is built static assets -> Go file server, not a Vite/Node server.
- Guard verification: Vite/esbuild and build tools do not enter the runtime image. The application uses Axios in a browser; follow-redirects is the Node adapter dependency, so the advisory alone does not prove browser credential leakage. The editor-related High requires its Windows/editor/dev-server conditions. The package lock and live advisories still establish maintenance debt.
- Code Snippet: Dockerfile uses `npm ci` then `npm run build`, and copies only the built UI into the Go build.
- Remediation: update affected direct/transitive packages in a controlled dependency update, rebuild and verify; avoid exposing development servers to untrusted networks. Do not use an automatic forced major upgrade without compatibility checks. Go advisories also require symbol/call-path verification; see dependency section.

### A03 — Public enrollment and authenticated telemetry have no per-source/device ingestion quota
- Severity: Medium.
- Verification Tier: Confirmed Exploit Path for unauthenticated database work; Defense-in-Depth / Conditional Risk for practical service exhaustion or sustained authenticated disk growth.
- Location: backend/internal/api/router.go:145-147; backend/internal/api/handlers.go:753-925 AgentEnroll, AgentHeartbeat:925 onward; backend/internal/database/db.go write-lock/pool.
- Attack / Dataflow Path: public POST /api/agent/enroll -> bounded JSON decode -> enrollment-key read -> up to machine UUID, IP and LOWER(name) queries -> credential rejection. There is no route-level rate/concurrency limiter before that work. A valid device token can also submit repeated reports and append metrics without the claimed check interval being enforced as an ingestion quota.
- Guard verification: login's eight-worker limiter and 4096-state caps apply to Login, not these routes. TLS, 256 KiB/1 MiB body limits and token checks are present and prevent an unauthenticated token takeover; they do not cap request count, queued write-lock waiters or telemetry rows per interval. Hostname matching before rejection also yields different responses for some inventory modes; it is not an authorization bypass.
- Code Snippet: enrollment performs `SELECT id, name FROM devices WHERE LOWER(name) = LOWER($1)` before its missing-key rejection.
- Impact: elevated database/CPU pressure and reduced monitoring availability; sustained valid-token abuse can increase metric storage. Exhaustion rate was not benchmarked and depends on deployment capacity/segmentation.
- Remediation: bounded per-source/global enrollment work, uniform early credential rejection where compatible with re-enrollment, per-agent report budgets, storage caps and cancellable database waits. Preserve agent renewal semantics and avoid adding collection privileges.

### A04 — Web redirects can pivot to unconfigured private destinations
- Severity: Medium, conditional on a malicious/compromised configured website or DNS authority and a reachable internal service.
- Verification Tier: Defense-in-Depth / Conditional Risk.
- Location: backend/internal/monitor/poller.go:305-340 checkWebsiteReachability / CheckRedirect; backend/internal/netpolicy/transport.go:14-40.
- Attack / Dataflow Path: operator configures a legitimate web target -> target later emits a redirect -> CheckRedirect permits another allowed unicast destination -> shared validated transport sends a GET to a private internal address and path not explicitly registered by that operator.
- Guard verification: the dialer correctly resolves, validates and connects to the same IP; proxies are disabled and loopback/link-local/multicast/unspecified targets are denied. The previously reported metadata/DNS rebinding validation/dial gap is closed. Private unicast destinations are intentionally permitted for internal monitoring; the remaining issue is unrestricted redirect origin/destination scope, including possible HTTPS-to-HTTP transitions, not the existence of private monitoring itself. API configuration requires an authenticated operator, but changing the remote website's redirect does not.
- Code Snippet: CheckRedirect rejects blocked classes and more than ten redirects; it does not require the original origin or a separately authorized destination set.
- Impact: blind internal GET requests, status/latency inference, or side effects on an insecure internal GET endpoint. No response-body exfiltration, metadata credential theft or real internal exploit was demonstrated.
- Remediation: restrict redirects to the original origin or an explicit operator-approved target set, prevent unintended TLS downgrade and retain validated-IP dialing. Do not block all legitimate private inventory or open additional firewall paths.

### A05 — Agent update download has no byte-size cap before checksum verification
- Severity: Low, conditional availability hardening.
- Verification Tier: Defense-in-Depth / Conditional Risk.
- Location: backend/cmd/agent/main.go:718-776 performUpgrade.
- Attack / Dataflow Path: accepted signed version/checksum instruction -> HTTPS response stream -> io.Copy into executable.update -> only after EOF is the computed checksum compared.
- Guard verification: TLS trust, same-origin download/redirect restrictions, Ed25519 manifest signature, SHA-256 and a 60-second client timeout are all present. An ordinary network attacker cannot substitute an executable. A bad authenticated origin/transport-identity holder could stream excessive content using a previously valid signed manifest without holding the Ed25519 private key; checksum verification would reject it only after disk consumption. A normal signer/server compromise already has wider powers and is not counted as a new RCE here.
- Code Snippet: `_, err = io.Copy(writer, resp.Body)`.
- Remediation: reject excessive Content-Length and enforce a hard streaming maximum with LimitReader(max+1), deletion on overflow and sufficient space checks. Bound enrollment error bodies similarly; their current io.ReadAll also lacks a response-size ceiling.

### A06 — Simultaneous outage classification does not consolidate notifications
- Severity: Low availability/contract defect.
- Verification Tier: Confirmed Exploit Path (static event/control flow; no customer outage generated).
- Location: backend/internal/incident/classifier.go:53-102 EvaluateSimultaneousOutages and :351 onward DispatchAlert; backend/internal/monitor/poller.go:260-266; backend/internal/incident/dispatch_limits.go.
- Attack / Dataflow Path: each completed incident -> EvaluateSimultaneousOutages changes classified_cause -> unconditional per-device DispatchAlert -> queue/provider sends.
- Guard verification: four workers, 128 pending jobs, bounded cooldown map and 429 retries now exist. The cooldown key includes IP and alert type, so it does not combine different devices. The classifier returns no suppress/group decision, and the subsequent per-device dispatch is not gated on the aggregate classification.
- Code Snippet: `incident.EvaluateSimultaneousOutages(dev.ID, incidentID)` followed by `incident.DispatchAlert(...)`.
- Impact: large real outages may fill the queue, drop notifications or produce alert fatigue. This is not an unbounded-goroutine finding; the old unbounded-dispatch issue was fixed.
- Remediation: short bounded correlation window and explicit grouping/suppression result, one aggregate notification and preserved individual incident records/recovery semantics. Do not invent a power-failure certainty from correlation alone.

## Dependency Evidence

Method: live npm bulk advisory API using only public lockfile names/versions, OSV querybatch for four selected Go modules, selected official Go advisory details, and read-only `go list -mod=readonly -deps`. The attempted local npm CLI invocation was unavailable; direct registry lookup was used instead. No manifest/lock updates, package installation or npm audit fix. No govulncheck symbol/call-graph run or full SBOM/container OS CVE scan.

11 npm advisory records were returned for lockfile packages. These are advisory records, not 11 proven project exploit paths; installed versions and affected ranges above were compared. Examples of primary advisory records:

| Package | Upstream severity | Advisory |
| --- | --- | --- |
| esbuild | moderate | [esbuild enables any website to send any requests to the development server and read the response ](https://github.com/advisories/GHSA-67mh-4wv8-2f99) |
| follow-redirects | high | [follow-redirects: Cross-realm sensitiveHeaders arrays are discarded and custom credentials can follow redirects ](https://github.com/advisories/GHSA-mrwp-f3q8-3g9p) |
| postcss-selector-parser | moderate | [PostCSS: Quadratic complexity in flat selector parsing allows CPU exhaustion ](https://github.com/advisories/GHSA-rj75-hqrm-r3gf) |
| vite | moderate | [launch-editor: NTLMv2 hash disclosure via UNC path handling on Windows ](https://github.com/advisories/GHSA-v6wh-96g9-6wx3) |
| vite | moderate | [Vite Vulnerable to Path Traversal in Optimized Deps `.map` Handling ](https://github.com/advisories/GHSA-4w7w-66w2-5vf9) |
| vite | low | [Vite: Cross origin script execution through Vite custom middleware ](https://github.com/advisories/GHSA-9jrq-w75r-8gcw) |
| vite | moderate | [Vite: Files outside `server.fs.allow` could be served when project paths match system paths on non-Windows machine ](https://github.com/advisories/GHSA-rq7h-c2jc-7f22) |
| vite | moderate | [launch-editor: escapeCmdArgs() omits % escaping on Windows ](https://github.com/advisories/GHSA-698v-4r3x-3vcv) |
| vite | moderate | [launch-editor: Editor CLI flag misinterpretation causing arbitrary command execution for some editors ](https://github.com/advisories/GHSA-r825-w8mm-5pxw) |
| vite | high | [launch-editor: `fs.existsSync()` existence check can be bypassed on Windows ](https://github.com/advisories/GHSA-587h-7wmj-h5pm) |
| vite | moderate | [vite: `server.fs.deny` bypass on Windows alternate paths ](https://github.com/advisories/GHSA-fx2h-pf6j-xcff) |

Go modules queried: github.com/gin-gonic/gin v1.9.1, golang.org/x/net v0.22.0, golang.org/x/crypto v0.23.0, modernc.org/sqlite v1.29.5. OSV returned records for x/net/x/crypto and none for the queried Gin/modernc versions; an empty API result does not establish package safety. Aliases (GO/GHSA) must not be double-counted. The full Go ecosystem, standard library, actual deployed compiler and all transitive modules were not comprehensively CVE-scanned.

Selected official records retrieved:
- GO-2024-2687: HTTP/2 CONTINUATION flood in net/http ([primary record](https://pkg.go.dev/vuln/GO-2024-2687)).
- GO-2024-3333: Non-linear parsing of case-insensitive content in golang.org/x/net/html ([primary record](https://pkg.go.dev/vuln/GO-2024-3333)).
- GO-2025-3503: HTTP Proxy bypass using IPv6 Zone IDs in golang.org/x/net ([primary record](https://pkg.go.dev/vuln/GO-2025-3503)).
- GO-2025-3595: Incorrect Neutralization of Input During Web Page Generation in x/net in golang.org/x/net ([primary record](https://pkg.go.dev/vuln/GO-2025-3595)).
- GO-2024-3321: Misuse of connection.serverAuthenticate may cause authorization bypass in golang.org/x/crypto ([primary record](https://pkg.go.dev/vuln/GO-2024-3321)).

The dependency graph includes x/net/html, http2/h2c and x/crypto/sha3/bcrypt; it does not include x/crypto/ssh. The SSH authorization advisory is therefore not a demonstrated application path. HTML/HTTP2 package inclusion is also not proof that the affected parsing/serving symbols are externally reachable through the configured JSON-only API/custom TLS listener. No blanket production CVE count was inferred. Native installation currently accepts an existing Go minor version >=22 without a security patch/EOL check; use a supported patched compiler. Floating Docker base tags and source downloads from main are release-integrity/reproducibility debt, not proof of an existing attacker-controlled package.

## Project Boundary Conditions Audit

| Contract | Result | Evidence / qualification |
| --- | --- | --- |
| No added attack surface | Partial / deployment-dependent | No discovery/SNMP/Redfish/IPMI collection path found; ICMP has no TCP fallback. Redirect scope A04 remains. Actual customer segmentation unverified. |
| Secret/customer isolation | Scoped pattern scan passed | 0 high-confidence private-key/Telegram-token pattern matches in the tracked scoped files. No source history or full entropy scanner; never a zero-leak guarantee. Runtime .env, DBs, backups and volume secrets were deliberately not read. |
| Input/network validation | Partial | NormalizeDevice mode/target checks and validated-IP transport present. Remaining A03/A04. Static DeleteDevice table concatenation uses a fixed internal allowlist, not user SQL. |
| SQLite | Implementation hardened; literal contract drift | Per-connection DSN PRAGMAs and application WriteLock exist. Pool remains 25, not the literal SetMaxOpenConns(1) specification. This alone proves neither corruption nor an exploitable vulnerability. Check specification and every write-lock caller before architectural change. |
| Authentication | Guarded, with accepted A01 | bcrypt cost 12, session expiry/revocation, length limits, mandatory first change, bounded Login state. Enrollment uses constant-time comparisons. Agent token generation is 32 random bytes, not the contract's 48; 256-bit entropy is not a practical weak-token finding. |
| Notification | Partial | Cooldown/bounded queue/429 retry present; aggregate suppression absent (A06). |
| DOM/XSS | No direct sink found in targeted source scan | No v-html/innerHTML/insertAdjacentHTML/eval/new Function sinks found. Vue text escaping and Telegram HTML escaping observed. Website href is guarded by model HTTP(S) normalization. This is not a proof of universal XSS absence. |
| Truthful telemetry | Generally bounded by freshness/mode | Unknown/stale states and agent/IP category guards observed. Incident correlation may label a hypothesis as power_outage; do not interpret it as measured power status. |

## 27-Point Cross-Stack Matrix

| # | Class | Outcome |
| ---: | --- | --- |
| 1 | SQL/GraphQL injection | Parameterized examined paths; fixed table-name allowlist; no GraphQL. |
| 2 | XSS/SSTI | No direct unescaped DOM sink identified; template/hash/URL boundaries inspected. |
| 3 | RCE/deserialization | OS ping target validation and argument vectors observed; deliberate installer execution requires trusted authenticated/local distribution. No unauthenticated RCE path established. |
| 4 | SSRF | Dial-time binding fixed; conditional redirect scope A04. |
| 5 | Auth/JWT/IDOR | Sessions are opaque tokens, not JWT. A01 accepted; single-appliance admin scope, not a proven multi-tenant platform. |
| 6 | Traversal/XXE | JSON backup parsing and fixed binary file selection; no XML parser. Remote archive extraction trusts official HTTPS source; no independent release signature demonstrated. |
| 7 | Upload handling | Authenticated backup upload with route/global body ceiling; no executable upload handler. Nested MaxBytesReader wrappers can make the outer 2 MiB ceiling stricter than the advertised 50 MiB import limit (compatibility issue, not bypass). |
| 8 | Business logic/races | Enrollment renewal prechecks precede serialized updates; concurrent authorized renewals can invalidate one another (operational advisory). No tokenless takeover established. |
| 9 | Secrets/PII | Scoped patterns only; A01 explicitly accepted. Backup exports intentionally contain protected fleet credentials; store them privately. |
| 10 | Dependencies | A02; live registry/selected Go advisory evidence and reachability limitations above. |
| 11 | Hook/signature mismatch | Explicit Ed25519 update and nonce-bound certificate payloads inspected; no framework hook seam identified. |
| 12 | Timers/cancellation | Login setup-request epoch/unmount guard present. AgentModal copy timer lacks explicit timeout cancellation (low UX debt, no security exploit demonstrated). |
| 13 | Half-wired attributes | setup_required is consumed by LoginModal; version/upgrade fields traced. |
| 14 | Metadata drift | Active source metadata agrees on 0.4.17; duplicated fallback/Windows resources still require release synchronization. |
| 15 | Test schema mismatch | Some inline test schemas exist; previous focused real-migration tests also exist. No tests executed or complete fixture parity claim. |
| 16 | Route guard coverage | Operator group protected; public health/enrollment/report/download/signer routes intentional. A03 quota gap. |
| 17 | Payload type mismatch | Setting conversions/device/backup normalization reviewed; no security bypass established. |
| 18 | Keys/zombie records | Explicit transactional child deletion and backup ID mapping observed. Ignored import errors in alert channel insertion are integrity debt. |
| 19 | LLM prompt injection | No application LLM system-prompt integration found; N/A. |
| 20 | Multiline sanitization | Install script encoded as a whole; no line-trimming of the decoded script path observed. |
| 21 | Normalization ordering | IP/URL parsing before probes; enrollment equality after trimming; no demonstrated bypass. |
| 22 | Teardown cascade | Device dependencies explicitly deleted. OS service uninstall intentionally keeps agent files; it is not secure deprovisioning/token revocation by itself. |
| 23 | Egress exhaustion | Bounded retry/dispatch; A06 aggregation and A03 ingestion. |
| 24 | DOM concatenation | Declarative Vue; textContent/value based clipboard fallback, no HTML concatenation sink. |
| 25 | Native/contract/actor seams | No project smart contracts or actor system; Go code reviewed. Third-party native dependency internals not fully audited. |
| 26 | Documentation leakage | README links a governance ADR; no leaked private key or hidden model instruction was established. Public project policies are not automatically confidential. |
| 27 | Live remote mutation | install/update intentionally compile and install on the target appliance; this is operator-authorized maintenance, not an undisclosed SSH mutation by this audit. Release rollback/workflow still needs deployment-level validation. |

## Rejected / Qualified Candidates

- Windows os.Rename overwrite failure was not reported: the inspected Go Windows implementation uses MoveFileEx with MOVEFILE_REPLACE_EXISTING. A platform runtime test was not performed, but treating all Windows replacements as impossible would be a false positive.
- The former separate DNS validation/dial metadata bypass was not repeated: the current dedicated dialer binds validation to the actual connection.
- Unauthenticated registered-agent token overwrite was not established: server mode and current-token/conditional enrollment-key guards were traced.
- No claim that publishing a public signing key is itself a vulnerability. Current nonce-bound trust metadata is signed with the existing appliance key and transports no agent credential over plaintext.
- No claim that Base64 authenticates/encrypts installer code. Trust is the authenticated operator delivery, pinned TLS/public key, restricted file permissions and binary checksum. Operator clipboard/script copies still contain enrollment credentials.

## Audit Scope & Unverified Runtime Risks

Manual tracing emphasized backend API routing/auth/enrollment/report/installers, agent transport/signature/update/service persistence, TLS metadata/listener, monitoring/destination policy, incident dispatch, backup export/import, database configuration, Docker/vanilla installers and frontend API/login/deployment/website links. All manifest-listed files were included in scoped content hashing/pattern scanning, not a line-by-line exploitation proof.

No Windows execution, installer reinstallation, container mutation, new test fixtures, password change, customer ping, provider notification, rate-limit stress test or DoS proof was performed. Existing tests were inspected selectively but not run. Actual production OS, Docker base digest/CVEs, Windows ACL inheritance, TLS issuance, firewall/WAF/proxy behavior, user-group permissions, tenant deployment topology and real data/secret values are unverified. Prior conversation test results are historical and were not silently treated as this audit's runtime evidence.

No universal security assurance is possible from this review. Priority is A03 quotas and controlled dependency refresh, then A04 redirect policy; A05/A06 improve availability. A01 remains operator-accepted.

### Scoped manifest

```text
.agents/AGENTS.md
.dockerignore
.gitignore
.memory-bank/active-session.json
.specs/bootstrap.md
.specs/boundary-conditions.md
.specs/constitution.md
Dockerfile
README.md
VERSION
backend/cmd/agent/agent.manifest
backend/cmd/agent/diag.go
backend/cmd/agent/main.go
backend/cmd/agent/metrics_fallback.go
backend/cmd/agent/metrics_linux.go
backend/cmd/agent/metrics_windows.go
backend/cmd/agent/metrics_windows_test.go
backend/cmd/agent/service_nonwindows.go
backend/cmd/agent/service_windows.go
backend/cmd/agent/transport.go
backend/cmd/agent/version.go
backend/cmd/agent/versioninfo.rc
backend/cmd/server/main.go
backend/cmd/server/migration.go
backend/cmd/server/protocol_listener.go
backend/go.mod
backend/go.sum
backend/internal/api/auth.go
backend/internal/api/auth_test.go
backend/internal/api/cors_test.go
backend/internal/api/handlers.go
backend/internal/api/hardening_test.go
backend/internal/api/installer_trust.go
backend/internal/api/inventory.go
backend/internal/api/monitoring_test.go
backend/internal/api/router.go
backend/internal/api/signer.go
backend/internal/api/signer_test.go
backend/internal/api/tls_bootstrap.go
backend/internal/backup/manager.go
backend/internal/backup/manager_test.go
backend/internal/backup/monitoring_test.go
backend/internal/database/db.go
backend/internal/database/db_lock_test.go
backend/internal/database/db_test.go
backend/internal/database/monitoring.go
backend/internal/database/monitoring_test.go
backend/internal/incident/classifier.go
backend/internal/incident/classifier_test.go
backend/internal/incident/dispatch_limits.go
backend/internal/models/models.go
backend/internal/models/monitoring.go
backend/internal/models/monitoring_test.go
backend/internal/monitor/monitoring_test.go
backend/internal/monitor/ping.go
backend/internal/monitor/poller.go
backend/internal/monitor/poller_test.go
backend/internal/netpolicy/transport.go
backend/internal/tlsbootstrap/bootstrap.go
backend/internal/version/version.go
backend/internal/version/version_test.go
docker-compose.yml
docker-install.ps1
docker-install.sh
docker.env.example
docs/docker.md
docs/operations.md
docs/security-upgrade-0.4.12.md
docs/security-upgrade-0.4.13.md
frontend/package-lock.json
frontend/package.json
frontend/src/App.vue
frontend/src/assets/main.css
frontend/src/components/AddDeviceModal.vue
frontend/src/components/AgentModal.vue
frontend/src/components/ChangePasswordModal.vue
frontend/src/components/ClassifyModal.vue
frontend/src/components/DeviceActions.vue
frontend/src/components/DeviceStatus.vue
frontend/src/components/IpDeviceTable.vue
frontend/src/components/LoginModal.vue
frontend/src/components/ServerTable.vue
frontend/src/components/SettingsModal.vue
frontend/src/components/Sidebar.vue
frontend/src/components/TelemetryInspector.vue
frontend/src/components/TopBar.vue
frontend/src/components/WebsiteTable.vue
frontend/src/devicePolicy.js
frontend/src/main.js
frontend/src/services/api.js
frontend/src/version.js
frontend/vite.config.js
install.sh
scripts/configure-tls.sh
scripts/ensure-go.sh
scripts/harden-collector.sh
update.sh
```
