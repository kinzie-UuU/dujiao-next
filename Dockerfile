# syntax=docker/dockerfile:1
# 生产前台和管理后台由独立容器提供。API 镜像保留 HTTP 服务及后台任务。
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine AS builder

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG APP_VERSION=v1.0.0
RUN echo "Building for $TARGETOS/$TARGETARCH$TARGETVARIANT"

WORKDIR /src

ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN set -eux; \
    export GOOS="$TARGETOS" GOARCH="$TARGETARCH"; \
    if [ "$TARGETARCH" = "arm" ] && [ -n "$TARGETVARIANT" ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    if [ "$TARGETARCH" = "amd64" ] && [ -n "$TARGETVARIANT" ]; then export GOAMD64="${TARGETVARIANT#v}"; fi; \
    go build -trimpath -tags release -ldflags="-s -w -X uuuaigc.com/api/internal/version.Version=${APP_VERSION} -X uuuaigc.com/api/internal/version.BuildType=release" -o /out/uuuaigc ./cmd/server

# ---- 运行时 ----
FROM alpine:latest

WORKDIR /app

RUN apk --no-cache add ca-certificates tzdata \
    && mkdir -p /app/db /app/uploads /app/logs

COPY --from=builder /out/uuuaigc /app/uuuaigc
COPY config.yml.example /app/config.yml.example

EXPOSE 8080

CMD ["./uuuaigc"]
