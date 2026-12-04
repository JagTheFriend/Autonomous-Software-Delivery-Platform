FROM golang:1.27-alpine

RUN addgroup -S sandbox \
    && adduser -S -G sandbox -u 10002 sandbox \
    && mkdir -p /tmp/go-cache /tmp/go \
    && chown -R sandbox:sandbox /tmp/go-cache /tmp/go

ENV CGO_ENABLED=0 \
    GOFLAGS=-mod=mod \
    GOCACHE=/tmp/go-cache \
    GOPATH=/tmp/go

USER sandbox
WORKDIR /workspace
CMD ["go", "test", "./..."]
