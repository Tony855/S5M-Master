# Multi-stage build: keep the runtime image small and run as non-root.
ARG GOLANG_IMAGE=golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa
ARG ALPINE_IMAGE=alpine:3.25.1@sha256:d9cf96350ec9866cddd85dd2e5aabdde338cd3171de5cac73f2d3f02f3eb21e6

FROM ${GOLANG_IMAGE} AS builder
RUN apk add --no-cache ca-certificates tzdata
ENV GOTOOLCHAIN=local

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags='-s -w' -o /out/S5M-Server .

FROM ${ALPINE_IMAGE}
RUN apk add --no-cache ca-certificates tzdata postgresql17-client && addgroup -S s5m && adduser -S -G s5m -h /app s5m \
 && mkdir -p /data/s5m-master-server/backups && chown -R s5m:s5m /data
WORKDIR /app
COPY --from=builder /out/S5M-Server /app/S5M-Server
ENV S5M_ADDR=:8080 \
    S5M_BACKUP=/data/s5m-master-server/backups
USER s5m
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -q -O /dev/null http://127.0.0.1:8080/api/v1/health || exit 1
ENTRYPOINT ["/app/S5M-Server"]
