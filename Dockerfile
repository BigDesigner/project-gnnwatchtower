# ==============================================================================
# GNNwatchtower - Multi-Stage Production Appliance Dockerfile
# Port: 3800 | Single Binary • Pure Go SQLite WAL • Embedded Vue 3 SPA
# License: GNU Affero General Public License v3 (AGPL-3.0)
# ==============================================================================

# Stage 1: Compile Vue 3 Frontend SPA
FROM node:20-alpine AS frontend-builder
WORKDIR /app/frontend
COPY frontend/package*.json ./
RUN npm install
COPY frontend/ ./
RUN npm run build

# Stage 2: Compile Pure Go Single Binary with Embedded UI + Windows/Linux Agents
FROM golang:1.22-alpine AS backend-builder
WORKDIR /app/backend
COPY VERSION /app/VERSION
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
# Copy compiled frontend into embed destination
COPY --from=frontend-builder /app/backend/cmd/server/dist ./cmd/server/dist
RUN APP_VERSION=$(tr -d '\r\n' < /app/VERSION) && \
    CGO_ENABLED=0 go build -ldflags="-s -w -X gnnwatchtower/internal/version.Version=$APP_VERSION" -o /app/gnnwatchtower ./cmd/server && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w -X gnnwatchtower/internal/version.Version=$APP_VERSION -X main.Version=$APP_VERSION" -o /app/gnnwatchtower-agent ./cmd/agent && \
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -X gnnwatchtower/internal/version.Version=$APP_VERSION -X main.Version=$APP_VERSION" -o /app/gnnwatchtower-agent.exe ./cmd/agent

# Stage 3: Final Appliance Runtime Image
FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata iputils curl
WORKDIR /opt/gnnwatchtower

COPY --from=backend-builder /app/gnnwatchtower /opt/gnnwatchtower/gnnwatchtower
COPY --from=backend-builder /app/gnnwatchtower-agent /opt/gnnwatchtower/bin/gnnwatchtower-agent
COPY --from=backend-builder /app/gnnwatchtower-agent.exe /opt/gnnwatchtower/bin/gnnwatchtower-agent.exe
COPY VERSION /opt/gnnwatchtower/VERSION

RUN addgroup -g 10001 watchtower && adduser -D -u 10001 -G watchtower watchtower \
 && mkdir -p /opt/gnnwatchtower/data /opt/gnnwatchtower/backups /opt/gnnwatchtower/logs /opt/gnnwatchtower/bin \
 && chown -R 10001:10001 /opt/gnnwatchtower
USER 10001:10001

EXPOSE 3800

VOLUME ["/opt/gnnwatchtower/data", "/opt/gnnwatchtower/backups"]

ENTRYPOINT ["/opt/gnnwatchtower/gnnwatchtower"]
