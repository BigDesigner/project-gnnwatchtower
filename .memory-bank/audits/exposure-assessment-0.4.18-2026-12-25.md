# Exposure assessment — 0.4.18 (2026-12-25)

Written before implementation, as required by ADR 0006. Operator instruction: fix every finding of the 2026-12-25 project review.

## Baseline
One TLS listener on the existing port. Collector sends one OS ping per scheduled IP target and HTTP(S) requests to operator-registered sites. Agents push outbound HTTPS reports. One administrator role. Browser loads fonts from Google.

## Delta

| Change | Exposure effect |
| --- | --- |
| Concurrent pings (max 8) | Same packets per target and same cadence; only the ordering changes. |
| Agent silence, service, resource and TLS expiry alerts | Evaluated from data already collected. Certificate expiry is read from the handshake the existing website check already performs. No new probe, port, credential or target. |
| Agent disk list | Agent reads local mounted-volume capacity with its current privileges and adds it to the existing report. Bounded to 64 entries by the server. |
| Read-only `viewer` role, user management, activity log | New authenticated, administrator-only API routes on the existing listener. The viewer role reduces privilege; it never receives settings, secrets, installers, agent tokens or backups. |
| Backup import limit 50 MiB | Administrator-only route; the previously documented ceiling becomes effective. Other routes stay at 2 MiB. |
| Appliance certificate renewal | Only the self-generated certificate is renewed; the private key is kept. Agents accept the new certificate only through the existing Ed25519-signed bootstrap. |
| Local fonts | Removes third-party requests from the operator browser. |

No listener, firewall path, target-side service, remote command, protocol fallback, capability or credential custody is added.

## Accepted limits
Alert thresholds are heuristics, not proof of hardware failure. Agent silence means missing reports, not a failed server. Activity records are stored in the same database an administrator controls and are not tamper-proof.
