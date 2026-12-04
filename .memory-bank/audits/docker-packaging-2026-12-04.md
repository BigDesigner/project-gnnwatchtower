# Docker packaging exposure assessment

Baseline: existing bridge-network Compose deployment, TCP 3800 published only on host loopback, UID/GID 10001, all capabilities dropped, no-new-privileges and a container-local ping group range. Existing persistent data/backups contain credentials and signing identity.

Changes retain that listener boundary and existing ping permissions. No host networking, Docker socket, target management protocol, credential or privilege is added. Remote publication requires an explicit host binding. An optional TLS_HOSTS list supplies certificate identities for the already-authorized host address; it does not publish any port or alter network access. Existing certificates are preserved rather than silently rotated. Runtime files are read-only except named data, backup and log volumes and bounded temporary storage. Build context excludes customer/runtime data. All binaries, including Windows resource metadata, are packaged by the builder; no build tools enter the runtime image.

Supported image target: linux/amd64. Docker daemon was unavailable during implementation; no image build, container execution or functional tests were performed. Compose configuration inspection is possible without a daemon. Remote firewall policy, route reachability, persistent volume ownership and TLS identity remain deployment-specific. ICMP filtering is reported as unavailable reachability, never bypassed by additional capabilities or fallback protocols.

Validation: `docker compose config --quiet` completed successfully. The server compiled locally with CGO disabled after the TLS_HOSTS change. This does not validate the Docker build stages, Windows resource compiler packages or container networking; those require a running Docker daemon. No functional tests were run.

## Local Docker execution

Docker Desktop 4.24.2 / Engine 24.0.6 was started on the operator's Intel Mac. The first build was interrupted when the daemon stopped (EOF); no root cause was established. After restarting Docker, the final compile stage was limited to GOMAXPROCS=2 and two Go build workers. The image built successfully, including Windows resource compilation and both agent binaries. npm ci reported four dependency advisories (two moderate, two high); dependency remediation was outside this smoke test and production readiness is not certified.

A fresh container was started with port 3800 bound only to host loopback. Observed server and Linux agent version: 0.4.16. HTTPS health returned healthy; UI returned 200; unauthenticated inventory returned 401. Bootstrap login succeeded without disclosing its password/token and mandatory password change remained enabled; general authenticated API access returned 403 before that change. The temporary login response was deleted and the restart cleared the test session. Windows binary presence was checked but not executed on this Mac.

UID/GID 10001, read-only root filesystem and CapDrop=ALL were confirmed. One ICMP echo to the container's own loopback succeeded without capabilities. After restarting the container, the public TLS certificate hash was unchanged and database/signing-key files remained present. No customer devices, notifications or remote agent installation were exercised. Container and persistent volumes are intentionally left running for the operator.
