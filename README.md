# ASDP — Autonomous Software Delivery Platform

ASDP turns a product prompt into a tested, reviewed, deliverable Git artifact.
The orchestrator is deterministic Go; LLM agents only make judgment calls
(planning, tests, implementation, merge resolution). Design details live in
[PLAN.md](PLAN.md); repo conventions live in [agent.md](agent.md).

**Status:** MVP complete. The API, pipeline, sandbox, delivery and observability
are implemented and covered by tests. Known gaps are listed at the end.

## Pipeline

1. **Stage 1 — Plan.** The planner returns a dependency-ordered goal list.
   The engine validates it (no cycles, safe paths, bounded count), records
   goals, and raises `PlanApproval` for gated projects.
2. **Stage 2 — Tests.** A test agent writes Go tests per goal; the sandbox
   runs them and they must fail before implementation. `TestReview` gates
   request-changes or approval.
3. **Stage 3 — Implement.** Goals run in dependency order. Worker writes
   files, tests run, failures retry within budget; exhausted goals raise
   `BlockedGoal` or `GoalApproval` depending on autonomy.
4. **Stage 4 — Integrate.** Goal worktrees merge sequentially. Conflicts go
   to the resolver and, if unresolved, to a `MergeConflict` human task.
5. **Stage 5 — Deliver.** The integration branch is packaged and an artifact
   archive is stored locally or uploaded to S3. `FinalReview` gates completion.

Autonomy: `full` skips human gates, `gated` requires plan, test and final
approval, `step` also requires approval before each goal.

### Human gates

| Task | Options | On expiry |
|---|---|---|
| `PlanApproval` | `approve`, `reject` | cancel |
| `GoalApproval` | `approve`, `reject` | pause |
| `TestReview` | `approve`, `request_changes`, `reject` | pause |
| `BlockedGoal` | `retry`, `skip`, `cancel` | fail |
| `MergeConflict` | `retry`, `skip`, `cancel` | fail |
| `FinalReview` | `approve`, `request_changes`, `reject` | pause |

Resolve a task with `POST /api/v1/human-tasks/{id}/resolve`. The decision must
be one of the task's `options`; anything else returns `422`. Resolution is
atomic: the task closes, the decision is applied, an event is written, and the
next stage is enqueued in one transaction.

## Architecture

```text
client ──HTTP──> Echo API ──transaction──> PostgreSQL (projects, goals,
                    │                       events, human_tasks, tests)
                    │                              │
                    └── enqueue stage ──> River queue ──> worker
                                                           │
                                              deterministic orchestrator
                                              ├─ agents ──> LLM (JSON only)
                                              ├─ git CLI (branches, merges)
                                              ├─ Docker sandbox (tests)
                                              └─ delivery (S3 / zip)
```

Postgres is the source of truth. A stage transition, its event row and the next
River job are written in one transaction, so a crash cannot leave a half-applied
state. LLM agents return structured JSON; Go validates it and owns every state
change, retry, budget check and timeout.

**Request lifecycle**

1. `POST /api/v1/projects` authenticates the bearer token, validates the body,
   stores the project + `project.created` event + stage-1 job in one
   transaction, and returns `202`.
2. A River worker picks up the stage and calls the orchestrator.
3. Each stage re-reads stored state, so retries and restarts are safe. A
   project on another stage, paused, or terminal is left alone.
4. Clients poll `GET /projects/{id}` or stream `GET /projects/{id}/events`
   with `Accept: text/event-stream`.

## Requirements

- Go 1.27+
- Docker + Docker Compose v2 (sandbox runs as sibling containers)
- PostgreSQL 18 (provided by compose)
- Optional S3-compatible store for artifacts (compose runs MinIO)
- `golangci-lint` v2.15+ for `make lint`

## Quick start (Docker Compose)

Prerequisites: Docker Engine with Compose v2, and your user able to talk to the
Docker socket (`docker info` must work). The app starts sibling sandbox
containers, so rootless or restricted Docker setups need extra configuration.

```bash
# 1. Pick any token with at least 16 characters.
export ASDP_API_TOKEN="$(openssl rand -hex 24)"

# 2. Build the sandbox image and start Postgres, MinIO, the app and telemetry.
make up

# 3. Check it is alive.
curl -s localhost:8080/healthz
```

`make up` builds the sandbox image, then starts Postgres, a local S3 server,
the app, an OpenTelemetry collector, Prometheus and Grafana. The deterministic
demo uses `ASDP_LLM=fake` by default and needs no API key.

Artifacts are uploaded to the local S3 bucket by default. The server is a
MinIO-compatible build (`pgsty/minio`, because upstream no longer publishes
community images); the bucket is created on startup.

- S3 API: <http://localhost:9000>
- S3 console: <http://localhost:9001> (`asdp` / `asdp-secret-key`)
- Bucket: `asdp`; objects are stored at `artifacts/<project-id>.zip`

`artifact_url` is a presigned URL valid for seven days and reachable from the
host because it uses `ASDP_S3_PUBLIC_ENDPOINT=localhost:9000`.

Useful commands:

```bash
docker compose ps                 # service status
docker compose logs -f app        # orchestrator logs
docker compose down               # stop, keep volumes
docker compose down -v            # stop and delete Postgres/S3/telemetry data
```

Use a real model by exporting variables before `make up`:

```bash
export ASDP_LLM=anthropic
export ASDP_ANTHROPIC_API_KEY=sk-ant-...
make up
```

To use an external S3-compatible store instead of the bundled one, set the
host and port without a scheme (Compose still starts the local server, but the
app ignores it):

```bash
export ASDP_S3_ENDPOINT=s3.amazonaws.com
export ASDP_S3_PUBLIC_ENDPOINT=s3.amazonaws.com
export ASDP_S3_BUCKET=your-bucket
export ASDP_S3_ACCESS_KEY=...
export ASDP_S3_SECRET_KEY=...
export ASDP_S3_USE_SSL=true
make up
```

Set `ASDP_S3_ENDPOINT=` (empty) to disable S3 and keep artifacts under
`ASDP_DATA_DIR/artifacts` instead.

- API: <http://localhost:8080>
- Swagger UI: <http://localhost:8080/docs>
- OpenAPI spec: <http://localhost:8080/openapi.yaml>
- Metrics: <http://localhost:8080/metrics>
- Prometheus: <http://localhost:9090>
- Grafana: <http://localhost:3000> (`admin` / `admin` by default). Set
  `GRAFANA_PORT` before `make up` if 3000 is already in use.

Create a demo project:

```bash
curl -s -X POST localhost:8080/api/v1/projects \
  -H "Authorization: Bearer $ASDP_API_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: demo-1" \
  -d @examples/create-project.json

curl -s localhost:8080/api/v1/projects \
  -H "Authorization: Bearer $ASDP_API_TOKEN"
```

The app applies goose and River migrations on startup. Postgres data lives in
the `pgdata` volume, S3 objects in `miniodata`, and worktrees plus local
artifact copies in `./data`.

The Docker socket is mounted into the app so the sandbox can start sibling
containers. This is an MVP-only trust decision; do not do this in production.

## Run locally

```bash
docker compose up -d postgres
export ASDP_DATABASE_URL='postgres://asdp:asdp@localhost:5432/asdp?sslmode=disable'
export ASDP_API_TOKEN="$(openssl rand -hex 24)"
export ASDP_OWNER_ID=local-owner
export ASDP_LLM=fake
export ASDP_HOST_DATA_DIR="$(pwd)/data"
make sandbox-image
make migrate
go run ./cmd/asdp
```

`ASDP_HOST_DATA_DIR` must be an absolute host path when the app itself runs in
a container. For `go run` on the host it can equal `ASDP_DATA_DIR`. S3 is left
unset in this section, so artifacts stay under `ASDP_DATA_DIR/artifacts`.

### Docker path caveat

Sandbox bind mounts must be host paths. The app uses `ASDP_DATA_DIR` inside
its container and translates to `ASDP_HOST_DATA_DIR` for `docker run`.
`make up` sets it to `$(pwd)/data`. Running compose by hand requires
`ASDP_HOST_DATA_DIR=/absolute/path/to/data` and
`DOCKER_GID=$(stat -c '%g' /var/run/docker.sock)`.

## API

All `/api/v1` routes require `Authorization: Bearer $ASDP_API_TOKEN`. Errors
always use `{"error":{"code","message"}}`. The full contract is
[`openapi.yaml`](openapi.yaml) at the repository root, served at `/docs`
(Swagger UI) and `/openapi.yaml`. `swagger.yaml` is a symlink to the same
document for tools that expect that filename.

To inspect or edit it with Swagger tooling:

```bash
# Swagger Editor (browser) — paste openapi.yaml, or run locally:
npx --yes @redocly/cli@latest lint openapi.yaml
npx --yes @redocly/cli@latest preview-docs openapi.yaml
```

| Method | Path | Purpose |
|---|---|---|
| POST | `/api/v1/projects` | create (requires `Idempotency-Key`) |
| GET | `/api/v1/projects` | list with `limit` + opaque `cursor` |
| GET | `/api/v1/projects/{id}` | status, stage, budget usage, artifact URL |
| POST | `/api/v1/projects/{id}/pause` | pause |
| POST | `/api/v1/projects/{id}/resume` | resume |
| POST | `/api/v1/projects/{id}/cancel` | cancel |
| GET | `/api/v1/projects/{id}/goals` | goals in execution order |
| GET | `/api/v1/projects/{id}/events` | JSON events or SSE stream |
| GET | `/api/v1/goals/{id}` | goal, optional `include=tests,runs` |
| PATCH | `/api/v1/goals/{id}` | edit a goal under review |
| POST | `/api/v1/goals/{id}/retry` | retry a blocked goal |
| GET | `/api/v1/human-tasks` | open/resolved task queue |
| POST | `/api/v1/human-tasks/{id}/resolve` | atomic decision + resume |

Event streams accept `Accept: text/event-stream` and resume from
`Last-Event-ID` (or `?after=`). `GET /healthz`, `/readyz`, `/metrics`,
`/docs` and `/openapi.yaml` are unauthenticated.

**Project status and stage**

| Field | Values |
|---|---|
| `status` | `Starting`, `Planning`, `AwaitingHuman`, `Ongoing`, `Integrating`, `Packaging`, `Completed`, `Paused`, `Error`, `Cancelled` |
| `stage` | `1` plan, `2` tests, `3` implement, `4` integrate, `5` deliver |
| goal `status` | `Pending`, `Ready`, `InProgress`, `Testing`, `Passed`, `Merged`, `Blocked`, `Failed` |

`POST /projects` requires `Idempotency-Key`. Replaying the same key with the
same body returns the original project; replaying it with a different body
returns `409 idempotency_conflict`. List endpoints use `limit` plus an opaque
`cursor` and return `next_cursor` when more rows exist.

## Configuration

| Variable | Default | Notes |
|---|---|---|
| `ASDP_ADDR` | `:8080` | listen address |
| `ASDP_DATABASE_URL` | — | required |
| `ASDP_API_TOKEN` | — | required, ≥16 chars |
| `ASDP_OWNER_ID` | `local-owner` | single-tenant owner |
| `ASDP_DATA_DIR` | `./data` | worktrees/artifacts inside the container |
| `ASDP_HOST_DATA_DIR` | `ASDP_DATA_DIR` | host path for sandbox bind mounts |
| `ASDP_MAX_BODY_BYTES` | `1048576` | request body cap |
| `ASDP_AUTO_MIGRATE` | `true` | run migrations on start |
| `ASDP_MAX_WORKERS` | `2` | River worker concurrency |
| `ASDP_LLM` | `anthropic` | `anthropic` or `fake` |
| `ASDP_ANTHROPIC_API_KEY` | — | required for `anthropic` |
| `ASDP_ANTHROPIC_MODEL` | `claude-sonnet-4-5` | model name |
| `ASDP_ANTHROPIC_INPUT_USD_PER_MTOK` | `3` | cost accounting |
| `ASDP_ANTHROPIC_OUTPUT_USD_PER_MTOK` | `15` | cost accounting |
| `ASDP_LLM_MAX_TOKENS` | `4096` | per request |
| `ASDP_LLM_TIMEOUT` | `2m` | per request |
| `ASDP_SANDBOX_IMAGE` | `asdp-sandbox-go:latest` | sandbox image |
| `ASDP_SANDBOX_TIMEOUT` | `5m` | per command |
| `ASDP_SANDBOX_MEMORY_MB` | `1024` | sandbox memory |
| `ASDP_SANDBOX_CPUS` | `1` | sandbox CPU cap |
| `ASDP_SANDBOX_PIDS` | `256` | PID cap |
| `ASDP_SANDBOX_UID` / `GID` | `10002` | sandbox user |
| `ASDP_S3_ENDPOINT` | `minio:9000` in Compose | S3 API host:port, no scheme; empty disables upload |
| `ASDP_S3_PUBLIC_ENDPOINT` | endpoint | host signed into presigned URLs |
| `ASDP_S3_BUCKET` | `asdp` in Compose | artifact bucket |
| `ASDP_S3_ACCESS_KEY` | `asdp` in Compose | S3 access key |
| `ASDP_S3_SECRET_KEY` | `asdp-secret-key` in Compose | S3 secret key |
| `ASDP_S3_REGION` | `us-east-1` | signing region |
| `ASDP_S3_USE_SSL` | `true`; Compose sets `false` | use HTTPS for S3 |
| `ASDP_S3_PRESIGN_TTL` | `168h` | artifact URL lifetime |
| `ASDP_OTEL_ENDPOINT` | — | OTLP HTTP endpoint (host:port) |
| `ASDP_OTEL_INSECURE` | `true` | plaintext OTLP |
| `ASDP_OTEL_SAMPLE_RATIO` | `1` | trace sampling |
| `ASDP_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

S3 delivery is disabled when the endpoint, bucket, access key or secret key is
empty: the artifact is written to `ASDP_DATA_DIR/artifacts` instead. Outside
Compose, TLS defaults to on; set `ASDP_S3_USE_SSL=false` for plain HTTP.

## Observability

- Traces are exported over OTLP HTTP when `ASDP_OTEL_ENDPOINT` is set and
  include HTTP spans plus pipeline jobs.
- `/metrics` exposes HTTP counters/latency, stage job counts/durations, Go
  runtime and process metrics, and cumulative LLM spend in micro-USD.
- `deploy/grafana` provisions the Prometheus datasource and an ASDP overview
  dashboard; `deploy/prometheus` scrapes the app and collector.

## Development

```bash
make build
make test
make test-race
make vet
make lint
make sqlc
```

Database-backed tests (projects, full pipeline) need Postgres and skip when
`TEST_DATABASE_URL` is unset:

```bash
docker compose up -d postgres
TEST_DATABASE_URL='postgres://asdp:asdp@localhost:5432/asdp?sslmode=disable' make test-race
```

## Security model

- Repository and user content is data, never instructions; agents cannot
  execute shell commands themselves.
- Secrets come from env and are never written to prompts or logs.
- Sandbox containers have no network, a read-only root filesystem, dropped
  capabilities, `no-new-privileges`, non-root user and PID/CPU/memory limits.
- Every project query is owner-scoped; foreign rows return 404.
- Budgets, heartbeats and task expiry are enforced by the engine.
- Changes to CI, Docker, deploy, k8s, helm, terraform, manifests and
  `agent.md` require human review before merge.
- The Docker socket mount is a known MVP risk, not production guidance.

## Known gaps

- Single-tenant auth (one env token = one owner).
- Private repository authentication is not implemented; `repo.url` must be
  reachable without embedded credentials.
- S3 is tested against an httptest fake and the bundled Compose server; no
  cloud bucket smoke test is part of `make test`.
- The Compose stack and real sibling sandbox containers are verified manually
  (full, gated and step projects, pause/resume/cancel, SSE and artifacts).
  `make test` still uses fakes and a command shim, so it does not require a
  Docker daemon.
- The sandbox requires a Docker daemon with permission to create sibling
  containers. It has no network, so a project must use the standard library or
  vendor its dependencies; the module cache is not pre-populated.
- The `bots` table is an unused schema placeholder.
- River horizontal scaling and webhooks are future work.
