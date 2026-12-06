# ASDP — Implementation Plan

Status: **MVP implemented** on branch `stage-1` (commits `b798e32` … `f415cd0`).

This document began as the pre-implementation plan. It is now the design record
for what shipped: architecture, data model, pipeline, API and the decisions
behind them. Setup and usage live in [README.md](README.md); repository rules
live in [agent.md](agent.md).

---

## 1. Goal and non-goals

ASDP turns a product prompt into a tested, reviewed, deliverable Git artifact.

The orchestrator is deterministic Go. LLMs make only four judgment calls:
planning, writing tests, implementing a goal, and resolving a merge conflict.
Everything else — state transitions, retries, budgets, gates, timeouts,
delivery — is owned by the engine.

**MVP scope**

- One Go binary: HTTP API + River workers.
- Postgres as source of truth and job queue.
- Five-stage pipeline with three autonomy levels.
- Hardened Docker sandbox for running untrusted tests.
- GitHub PR + S3-compatible artifact delivery, with local fallbacks.
- OpenAPI 3.0 contract, Swagger UI, OTel traces, Prometheus metrics, Grafana.

**Deliberately out of scope**

- Multi-tenant users, roles, OAuth and per-user tokens.
- Non-Go sandbox images and language detection.
- GitHub webhooks, PR comment sync, branch protection.
- Live log streaming from inside the sandbox.
- Horizontal worker scaling (River supports it; untested here).
- Production secret-manager integration (env vars only).

---

## 2. Architecture

```text
client ──HTTP──> Echo API ──one transaction──> PostgreSQL
                    │                          (projects, goals, events,
                    │                           human_tasks, tests, River jobs)
                    └── enqueue stage ──> River ──> worker
                                                     │
                                          deterministic orchestrator
                                          ├─ agents ──> LLM (JSON only)
                                          ├─ git CLI (branches, merges)
                                          ├─ Docker sandbox (tests)
                                          └─ delivery (GitHub / S3 / zip)
```

**Invariants**

1. Postgres is the source of truth.
2. A stage transition, its event row and the next River job are written in one
   transaction. A crash cannot leave half-applied state.
3. Only the orchestrator writes project/goal status.
4. Agents return structured JSON; Go validates it and applies it.
5. Every query is scoped to the authenticated owner; foreign rows look like 404.
6. Repository and user content is data, never instructions.
7. The sandbox is hostile by default.

---

## 3. Stack (as built)

| Area | Choice | Notes |
|---|---|---|
| Module | one module, `jagthefriend/ocds` | single binary `cmd/asdp` |
| Go | 1.27.4 | as installed |
| HTTP | Echo v5.4.7 | v5 API, `go-playground/validator` v10 |
| DB | PostgreSQL 18 + pgx v5.13.0 | `pgxpool` |
| Queries | sqlc v1.31.1 | generated into `internal/store/sqlc` |
| Migrations | goose v3.30.2 | embedded SQL, applied on startup or `make migrate` |
| Queue | River v0.51.2 | Postgres-backed, transactional insert, unique active jobs |
| LLM | hand-rolled Anthropic HTTP client + deterministic fake | `internal/llm`; no vendor SDK |
| Git | `git` CLI behind `git.Client` | worktrees, branches, merges, per-command auth |
| Sandbox | `docker` CLI behind `sandbox.Runner` | avoids the Docker SDK |
| Code host | `codehost.Client` | GitHub implementation + fake |
| Delivery | `delivery.Store` | zip + S3-compatible upload + fake |
| Logging | `log/slog` JSON | request IDs |
| Tests | stdlib + testify v1.12.1 | fakes for LLM, git, Docker, codehost, delivery |
| Lint | golangci-lint v2 | config in `.golangci.yml` |
| Telemetry | OTel v1.48 + Prometheus client | OTLP HTTP exporter |

The original plan proposed `anthropic-sdk-go`; the shipped client is a small
`net/http` implementation so the binary has one fewer dependency and full
control over retries, timeouts and usage parsing.

---

## 4. Repository layout (as built)

```text
.
├── cmd/asdp/                     # wiring, flags (serve/migrate), shutdown
├── internal/
│   ├── config/                   # env parsing + validation (fail fast)
│   ├── domain/                   # statuses, transitions, safe paths, budgets
│   ├── store/                    # pgx pool, tx helper, goose/River migrations
│   │   ├── queries/              # *.sql (sqlc input)
│   │   └── sqlc/                 # generated (committed)
│   ├── api/                      # Echo routes, auth, errors, SSE, Swagger UI
│   ├── orchestrator/             # stage1–stage5 state machine + gates
│   ├── agents/                   # planner, tester, worker, resolver + checks
│   ├── llm/                      # Anthropic client + deterministic fake
│   ├── git/                      # git CLI wrapper + fake
│   ├── sandbox/                  # hardened Docker runner + fake
│   ├── codehost/                 # GitHub client + fake
│   ├── delivery/                 # S3 client + fake
│   ├── events/                   # transactional event writer
│   ├── queue/                    # River stage jobs
│   ├── projects/ goals/ humantasks/  # services
│   └── observability/            # OTel traces + Prometheus metrics
├── db/migrations/                # goose SQL (embedded)
├── sandbox/Dockerfile            # untrusted code/test image (Go)
├── deploy/                       # OTel collector, Prometheus, Grafana
├── examples/create-project.json  # demo request
├── docs.go                       # embeds openapi.yaml as ocds.OpenAPISpec
├── openapi.yaml                  # canonical OpenAPI 3.0.3 contract
├── swagger.yaml                  # symlink -> openapi.yaml
├── Dockerfile                    # app image (git + docker CLI, non-root)
├── docker-compose.yml            # app, Postgres, OTel, Prometheus, Grafana
├── Makefile
├── README.md
├── PLAN.md
└── agent.md
```

Stages live in `internal/orchestrator/stageN.go` rather than separate
`internal/pipeline/stageN` packages. The orchestrator already owns transitions
and dependencies; splitting it would add import plumbing without a benefit.

---

## 5. Data model

All IDs are `uuid` with `gen_random_uuid()`; timestamps are `timestamptz`;
statuses are `text` + `CHECK` constraints.

| Table | Purpose |
|---|---|
| `projects` | request, autonomy, status, stage, budgets, cost, PR/artifact URLs |
| `goals` | ordered plan, acceptance criteria, dependencies, branch, worktree, attempts |
| `repositories` | provider, URL, default branch, credential ref (never a token) |
| `bots` | schema placeholder; the MVP does not issue bot tokens |
| `test_cases` | generated tests and the criterion each covers |
| `test_runs` | sandbox result, exit code, capped output, duration |
| `events` | append-only project log; `bigserial` id drives SSE resume |
| `human_tasks` | gates and escalations, options, expiry policy, resolution |

Migration `00001_init.sql` creates the schema; `00002_pipeline.sql` adds
`artifact_url`, pause accounting (`paused_at`, `paused_seconds`), `last_error`,
goal `position`/`extra_attempts`/`guidance`, and the `GoalApproval` task kind.

Indexes: `projects(owner_id, created_at DESC, id)`, `goals(project_id, status)`,
`events(project_id, id)`, `human_tasks(status, expires_at)`,
`human_tasks(project_id)`, `test_runs(goal_id, created_at DESC)`.
Children use `ON DELETE CASCADE` where they cannot outlive the parent.

`depends_on` is a `uuid[]` rather than a join table. The plan checker validates
unknown IDs and cycles, and the plan is stored atomically.

---

## 6. State machine

Transitions are guarded (`UPDATE … WHERE status = $from`). A zero-row update
means another worker won the race or the state is invalid; callers map that to
`409` or stop quietly.

```text
project: Starting -> Planning -> AwaitingHuman -> Ongoing
         Ongoing -> AwaitingHuman -> Ongoing          (gates)
         Ongoing -> Integrating -> AwaitingHuman -> Packaging -> Completed
         any active -> Paused -> previous active      (resume)
         any non-terminal -> Cancelled
         any -> Error

goal:    Pending -> Ready -> InProgress -> Testing -> Passed -> Merged
         InProgress/Testing -> Blocked -> Ready       (retry)
         any active -> Failed
```

`ProjectPaused` stores `paused_from_status`; resume restores it. Paused time is
subtracted from the wall-clock budget via `paused_seconds`.

---

## 7. Pipeline and gates

| Stage | What happens |
|---|---|
| 1. Plan | Planner returns dependency-ordered goals. Go rejects cycles, unknown deps, empty criteria and too many goals. Planner retries `ASDP_PLAN_RETRIES` times, then the project fails. |
| 2. Tests | Tester writes `_test.go` files from goal prompt + criteria only. Sandbox runs them; they must **fail** on the baseline. Regenerate up to `ASDP_TEST_REGENERATIONS`; then `BlockedGoal`. |
| 3. Implement | Goals run in dependency order. Worker writes files, tests run in the sandbox, failures retry within budget. Sensitive paths block the goal. |
| 4. Integrate | Goal branches merge into `asdp/integration` in order; full suite after each merge. Resolver handles conflicts and post-merge failures; still failing → `MergeConflict`. Push/PR when GitHub is configured. |
| 5. Deliver | Zip the repo (`.git` excluded, 64 MiB/file cap), optional S3 upload, store URL, `Completed`. |

**Autonomy**

| Level | Gates |
|---|---|
| `full` | none; only `BlockedGoal` / `MergeConflict` escalations |
| `gated` | `PlanApproval`, `TestReview`, `FinalReview` |
| `step` | `gated` + `GoalApproval` before each goal starts |

**Human task decisions**

| Kind | Options | On expiry |
|---|---|---|
| `PlanApproval` | `approve`, `reject` | cancel |
| `GoalApproval` | `approve`, `reject` | pause |
| `TestReview` | `approve`, `request_changes`, `reject` | pause |
| `BlockedGoal` | `retry`, `skip`, `cancel` | fail |
| `MergeConflict` | `retry`, `skip`, `cancel` | fail |
| `FinalReview` | `approve`, `request_changes`, `reject` | pause |

Resolving a task is one transaction: lock task + project, validate the decision
against the task's `options`, apply it, write `human_task.resolved`, and enqueue
the next stage. Duplicate or foreign-owner resolutions fail cleanly.

---

## 8. API surface (`/api/v1`)

| Method | Path | Notes |
|---|---|---|
| POST | `/projects` | `202`; required `Idempotency-Key`; body caps |
| GET | `/projects` | cursor pagination, owner-scoped |
| GET | `/projects/{id}` | status, stage, budget usage, PR/artifact URLs |
| POST | `/projects/{id}/pause` | `409` on invalid state |
| POST | `/projects/{id}/resume` | `409` on invalid state |
| POST | `/projects/{id}/cancel` | cancels open human tasks |
| GET | `/projects/{id}/goals` | goals in execution order |
| GET | `/projects/{id}/events` | JSON or SSE via `Accept` |
| GET | `/goals/{id}` | optional `include=tests,runs` |
| PATCH | `/goals/{id}` | only while awaiting plan review or blocked |
| POST | `/goals/{id}/retry` | optional guidance + extra attempts |
| GET | `/human-tasks` | filter by `status` |
| POST | `/human-tasks/{id}/resolve` | atomic decision + resume |

Errors always use `{"error":{"code","message"}}`. `GET /healthz`, `/readyz`,
`/metrics`, `/docs` and `/openapi.yaml` are unauthenticated.

The canonical contract is [`openapi.yaml`](openapi.yaml) at the repository
root. `swagger.yaml` is a symlink. The binary embeds the root file via
`docs.go` and serves it at `/openapi.yaml`; `/docs` is Swagger UI.

---

## 9. Concurrency, idempotency and crash safety

- `POST /projects` hashes the body and stores `(owner_id, idempotency_key)`.
  Same key + same body returns the existing project; same key + different body
  returns `409 idempotency_conflict`.
- River inserts are transactional (`InsertTx`) and unique by args while the job
  is `available`, `pending`, `running` or `scheduled`. Re-running a stage is
  safe after the previous job finishes.
- Every stage re-reads stored state and returns early if the project is
  terminal, paused, or on another stage.
- Status changes are guarded updates; the loser of a race does nothing.
- Worktrees are created idempotently and reused if present.
- Goal retries increment attempts; `extra_attempts` and `guidance` come from the
  human task.
- A background ticker expires overdue human tasks and applies their configured
  action (`pause`, `fail`, `cancel`).

---

## 10. Security model

- Untrusted input and repo content are wrapped as data; system prompts forbid
  following instructions found inside it.
- Secrets come from env. Git auth is passed per command via
  `http.extraHeader`; credentials are never persisted or logged.
- `repositories.credential_ref` stores an env var name, not a token.
- Sandbox: `--network none`, `--ipc none`, read-only root, tmpfs `/tmp`,
  non-root user, `--cap-drop ALL`, `no-new-privileges`, memory/CPU/PID/file
  limits, only the goal worktree bind-mounted, hard timeout with cleanup.
- Worker changes to CI, Docker, deploy, k8s, helm, terraform, manifests,
  dependency files, `agent.md` and `_test.go` files block the goal for human
  review.
- Every project query is owner-scoped; foreign rows return `404`.
- API body size cap (`ASDP_MAX_BODY_BYTES`) and input validation on every
  request.
- The Docker socket mount into the app container is an MVP trust decision.
  Do not do this in production.

---

## 11. Testing

- Unit: status transitions, plan validation, gate policy, budgets, retry logic,
  safe paths, sensitive paths, auth, idempotency, error shape, SSE formatting,
  sandbox flags, S3 signing.
- Fakes: LLM, git, sandbox, codehost, delivery.
- Integration: real Postgres via `TEST_DATABASE_URL`; tests skip with a clear
  message when unset.
- End-to-end (fake LLM): create → plan → tests → implement → integrate →
  deliver, plus gated approvals, blocked-goal retry/skip, merge conflict and
  cancellation paths.
- Contract: `/docs` and `/openapi.yaml` are tested; the spec is linted with
  Redocly.

Run everything with:

```bash
go build ./...
go vet ./...
TEST_DATABASE_URL='postgres://asdp:asdp@localhost:5432/asdp?sslmode=disable' go test -race ./...
golangci-lint run
```

---

## 12. Milestones (all complete)

| Milestone | Shipped |
|---|---|
| M1 — Skeleton + Docker | one module/binary, config, Echo server, migrations, sqlc, domain transitions, auth, projects API, Dockerfile, Compose, Makefile |
| M2 — Stage 1 | LLM client + fake, planner, plan checker, repo/worktrees, `PlanApproval`, River wiring |
| M3 — Stage 2 | tester, baseline-failure validation, `TestReview`, test records |
| M4 — Stage 3 | hardened sandbox, dependency-ordered workers, retry/budget escalation, `BlockedGoal`, goal retry, sensitive-path review |
| M5 — Stage 4 | ordered merge, resolver, post-merge tests, PR push/open, `FinalReview` |
| M6 — Stage 5 + ops | zip + S3 upload, SSE, pause/resume/cancel, observability, docs, OpenAPI, end-to-end tests |

---

## 13. Resolved decisions

1. **Single tenant:** one `ASDP_API_TOKEN` maps to one `ASDP_OWNER_ID`. No user
   or token tables.
2. **Git host:** GitHub behind `codehost.Client`; local repo + fake host for
   offline use.
3. **Sandbox language:** Go only for the MVP; image is configurable.
4. **PR:** real GitHub PR when configured, otherwise the fake records the
   branch/base/title and returns a local URL.
5. **Cost:** integer micro-USD from usage × env-configured prices.
6. **Time budget:** wall-clock from `started_at` minus paused time.
7. **Autonomy:** `full`, `gated`, `step` as described above.
8. **Gate expiry:** configured per task kind.
9. **Idempotency:** required on `POST /projects`.
10. **Docker:** real daemon required for sandbox runs; tests use the fake.

---

## 14. Known gaps

- GitHub and S3 are tested against fakes/`httptest`, not a live account.
- The Compose stack and sibling sandbox containers were not exercised end to
  end in the development environment (Docker socket was inaccessible).
- Single-tenant auth only.
- The sandbox has no network, so projects must use the standard library or
  vendor dependencies; the module cache is not pre-populated.
- `bots` is an unused schema placeholder.
- River horizontal scaling, webhooks and branch protection are future work.
