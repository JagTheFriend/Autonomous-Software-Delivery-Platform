# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/asdp ./cmd/asdp

FROM alpine:3.22
RUN apk add --no-cache ca-certificates git openssh-client docker-cli \
    && addgroup -S asdp \
    && adduser -S -G asdp -u 10001 asdp \
    && mkdir -p /data \
    && chown asdp:asdp /data
COPY --from=build /out/asdp /usr/local/bin/asdp
USER asdp
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["asdp"]
