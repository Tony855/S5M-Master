# Multi-stage build: keep the runtime image small and run as non-root.
ARG GOLANG_IMAGE=golang:1.27.5-alpine@sha256:cf40e1b34de12ac6ed54971f02603801f1ae6071e4cf469d34af8b5f7ac5be3b
ARG ALPINE_IMAGE=alpine:3.21@sha256:bc21487101ae47172509130ee1092cc273a831968d64b617776d1f69c81e42ab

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
