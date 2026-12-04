# syntax=docker/dockerfile:1
ARG NODE_IMAGE=node:24-alpine
ARG GO_IMAGE=golang:1-alpine
ARG RUNTIME_IMAGE=alpine:3

FROM ${NODE_IMAGE} AS frontend-builder
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY VERSION /app/VERSION
COPY frontend/ ./
RUN npm run build

FROM ${GO_IMAGE} AS backend-builder
RUN apk add --no-cache mingw-w64-gcc mingw-w64-binutils
WORKDIR /app/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY VERSION /app/VERSION
COPY --from=frontend-builder /app/backend/cmd/server/dist ./cmd/server/dist
RUN cd cmd/agent && x86_64-w64-mingw32-windres versioninfo.rc -O coff -o rsrc_windows_amd64.syso
RUN --mount=type=cache,target=/root/.cache/go-build APP_VERSION=$(tr -d '\r\n' < /app/VERSION) && \
    GOMAXPROCS=2 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -p 2 -buildvcs=false -trimpath -ldflags="-s -w -X gnnwatchtower/internal/version.Version=$APP_VERSION" -o /out/gnnwatchtower ./cmd/server && \
    GOMAXPROCS=2 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -p 2 -buildvcs=false -trimpath -ldflags="-s -w -X gnnwatchtower/internal/version.Version=$APP_VERSION -X main.Version=$APP_VERSION" -o /out/bin/gnnwatchtower-agent ./cmd/agent && \
    GOMAXPROCS=2 CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -p 2 -buildvcs=false -trimpath -ldflags="-s -w -X gnnwatchtower/internal/version.Version=$APP_VERSION -X main.Version=$APP_VERSION" -o /out/bin/gnnwatchtower-agent.exe ./cmd/agent

FROM ${RUNTIME_IMAGE}
LABEL org.opencontainers.image.source="https://github.com/BigDesigner/project-gnnwatchtower" \
      org.opencontainers.image.licenses="AGPL-3.0-only"
RUN apk add --no-cache ca-certificates tzdata iputils curl \
 && addgroup -g 10001 watchtower && adduser -D -u 10001 -G watchtower watchtower \
 && mkdir -p /opt/gnnwatchtower/data /opt/gnnwatchtower/backups /opt/gnnwatchtower/logs \
 && chown -R 10001:10001 /opt/gnnwatchtower \
 && chmod 700 /opt/gnnwatchtower/data /opt/gnnwatchtower/backups /opt/gnnwatchtower/logs
WORKDIR /opt/gnnwatchtower
COPY --from=backend-builder /out/ ./
COPY VERSION LICENSE ./
ENV SERVER_PORT=3800 BIND_ADDRESS=0.0.0.0 DB_PATH=/opt/gnnwatchtower/data/gnnwatchtower.db TLS_ENABLED=true
USER 10001:10001
EXPOSE 3800
VOLUME ["/opt/gnnwatchtower/data", "/opt/gnnwatchtower/backups", "/opt/gnnwatchtower/logs"]
ENTRYPOINT ["/opt/gnnwatchtower/gnnwatchtower"]
