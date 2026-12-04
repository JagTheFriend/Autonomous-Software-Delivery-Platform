# ASDP — Autonomous Software Delivery Platform (MVP)

The Orchestrator is deterministic Go code. LLM agents are only used for
judgment (planning, tests, code, merge resolution). The full design lives in
[PLAN.md](PLAN.md).

**Status: M1 (skeleton) complete.** Stage 1–5 pipeline, agents, sandbox, git
worktrees, gates, and delivery are still TODO; see [PLAN.md](PLAN.md).

## Requirements

- Go 1.27+
- Docker + Docker Compose v2
- PostgreSQL 19 (provided by compose)
- golangci-lint v2.15+ for `make lint`
- sqlc is run through `go run` by `make sqlc`

## Run with Docker Compose

```bash
export ASDP_API_TOKEN="$(openssl rand -hex 24)"
make up
curl -s localhost:8080/healthz
```

The app applies goose and River migrations on startup. Postgres data lives in
the `pgdata` volume; worktrees live in `./data`.

The Docker socket is mounted into the app so the future sandbox can start
sibling containers. This is an MVP-only trust decision; do not do this in
production.

### Docker path caveat

When the sandbox runs as a sibling container, bind-mount paths must be host
paths. The app uses `ASDP_DATA_DIR` inside its container and translates to
`ASDP_HOST_DATA_DIR` when invoking `docker run`. `make up` sets it to
`$(pwd)/data`. If you run compose by hand, export
`ASDP_HOST_DATA_DIR=/absolute/path/to/data` and `DOCKER_GID=$(stat -c '%g'
/var/run/docker.sock)`.

## Run locally

```bash
docker compose up -d postgres
export ASDP_DATABASE_URL='postgres://asdp:asdp@localhost:5432/asdp?sslmode=disable'
export ASDP_API_TOKEN="$(openssl rand -hex 24)"
make migrate
go run ./cmd/asdp
```

## API (M1)

All `/api/v1` routes require `Authorization: Bearer $ASDP_API_TOKEN`.
Errors always use `{"error":{"code","message"}}`.

```bash
curl -s -X POST localhost:8080/api/v1/projects \
  -H "Authorization: Bearer $ASDP_API_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-1" \
  -d @examples/create-project.json

curl -s localhost:8080/api/v1/projects \
  -H "Authorization: Bearer $ASDP_API_TOKEN"

curl -s localhost:8080/api/v1/projects/<id> \
  -H "Authorization: Bearer $ASDP_API_TOKEN"
```

- `POST /projects` requires `Idempotency-Key` (max 128 chars). Reusing a key
  with a different body returns `409`.
- `GET /projects` uses `limit` (1–100, default 20) and opaque `cursor`.
- `GET /projects/{id}` is owner-scoped; a project owned by someone else is 404.
- `GET /healthz` and `GET /readyz` are outside `/api/v1` and unauthenticated.

## Configuration

| Variable | Default | Notes |
|---|---|---|
| `ASDP_ADDR` | `:8080` | listen address |
| `ASDP_DATABASE_URL` | — | required |
| `ASDP_API_TOKEN` | — | required, ≥16 chars for the server |
| `ASDP_OWNER_ID` | `local-owner` | single-tenant owner |
| `ASDP_DATA_DIR` | `./data` | worktrees/artifacts inside the container |
| `ASDP_HOST_DATA_DIR` | `ASDP_DATA_DIR` | host path used for sandbox bind mounts |
| `ASDP_MAX_BODY_BYTES` | `1048576` | request body cap |
| `ASDP_AUTO_MIGRATE` | `true` | run migrations on server start |
| `ASDP_MAX_WORKERS` | `2` | River worker concurrency |
| `ASDP_SANDBOX_IMAGE` | `asdp-sandbox-go:latest` | M4 sandbox image |
| `ASDP_DEFAULT_MAX_TIME_SECONDS` | `3600` | default per-project budget |
| `ASDP_DEFAULT_MAX_COST_MICROS` | `5000000` | default per-project budget ($5) |
| `ASDP_DEFAULT_MAX_ATTEMPTS` | `3` | default attempts per goal |
| `ASDP_MAX_TIME_SECONDS` | `86400` | server cap |
| `ASDP_MAX_COST_MICROS` | `50000000` | server cap ($50) |
| `ASDP_MAX_ATTEMPTS` | `10` | server cap |
| `ASDP_ANTHROPIC_API_KEY` | — | M2 |
| `ASDP_ANTHROPIC_MODEL` | `claude-sonnet-4-5` | M2 |
| `ASDP_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

## Development

```bash
make build
make test
make test-race
make vet
make lint
make sqlc
```

Database-backed tests use `TEST_DATABASE_URL` and skip when it is unset:

```bash
docker compose up -d postgres
TEST_DATABASE_URL='postgres://asdp:asdp@localhost:5432/asdp?sslmode=disable' make test-race
```

## Security notes (M1)

- Untrusted input is validated and size-capped; repository URLs with embedded
  passwords are rejected.
- Secrets are read from env. `repositories.credential_ref` stores only an env
  var name, never a token.
- Auth compares SHA-256 digests in constant time; every project query is
  owner-scoped.
- The app is single-tenant for the MVP: one env token maps to one owner ID.
- The Docker socket mount is required for the sandbox milestone and is not
  production-safe.

## M1 stubs / TODO

- `RunStage1` only logs; Planner, PlanChecker, repo creation, worktrees, and
  Gate 1 land in M2.
- Goals, tests, sandbox, merge, PR, delivery, SSE, pause/resume/cancel and
  human-task routes are not exposed yet.
- Docker/DB integration tests skip without `TEST_DATABASE_URL`.
