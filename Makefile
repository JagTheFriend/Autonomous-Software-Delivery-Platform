SHELL := /bin/bash
APP := asdp
DB_URL ?= postgres://asdp:asdp@localhost:5432/asdp?sslmode=disable
DOCKER_GID ?= $(shell stat -c '%g' /var/run/docker.sock 2>/dev/null || echo 999)
ASDP_HOST_DATA_DIR ?= $(CURDIR)/data
export DOCKER_GID
export ASDP_HOST_DATA_DIR

.PHONY: build test test-race vet lint sqlc migrate data up down logs sandbox-image tidy

build:
	go build -o bin/asdp ./cmd/asdp

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate

migrate:
	ASDP_DATABASE_URL="$(DB_URL)" go run ./cmd/asdp migrate

data:
	mkdir -p data && chmod 0777 data

up: data sandbox-image
	docker compose up --build -d

down:
	docker compose down

logs:
	docker compose logs -f app

sandbox-image:
	docker build -t $${ASDP_SANDBOX_IMAGE:-asdp-sandbox-go:latest} sandbox

tidy:
	go mod tidy
