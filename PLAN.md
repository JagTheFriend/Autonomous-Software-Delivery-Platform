# ASDP — Implementation Plan (MVP)

Status: **awaiting your "go"**. No production code will be written until then.

This plan covers the whole brief, with Docker + Docker Compose treated as
first-class deliverables (not an afterthought).

---

## 1. Current repo assessment

The repo is a very early skeleton:

- `server/` — Echo v5 app, `GET /api/health`, dummy Stage 1 routes under
  `/api/stage-1/...`, `go-playground/validator`.
- `stage-1/` — dummy `Stage1Outcomes` interface + `fmt.Println` services.
- `stage-2/`, `stage-3/`, `stage-4/`, `common/`, `database/` — empty modules.
- `go.work` references all modules; the root `go.mod` (`jagthefriend/ocds`)
  has no packages, so `go build ./...` from the root fails.
- No database, migrations, queue, auth, tests, Docker, or compose.

**Proposal:** replace the dummy skeleton with the structure below. The existing
routes are not the required API (`/api/v1`, 11 endpoints), and the per-stage
modules have no code, so there is nothing worth preserving except the Echo v5
choice and the validator dependency. I will delete the placeholder modules and
the dummy handlers. Say so now if you want them kept.

---

## 2. Decisions I recommend (and why)

| Area | Choice | Notes |
|---|---|---|
| Module layout | **One Go module** `jagthefriend/ocds`, one binary `cmd/asdp` | The brief says "modular monolith, one binary". `go.work` adds no value with one module; I will remove it (or keep a one-line `use .` if you insist). |
| Go | installed **1.27.4** | Brief says 1.22+; use what is installed. |
| HTTP | **Echo v5.4.7** | Latest Echo; already used. v5 API differs from v4, so follow v5 docs. |
| DB driver | **pgx v5.13.0** + `pgxpool` | |
| Queries | **sqlc v1.31.1** | Generate into `internal/store/sqlc`. |
| Migrations | **goose v3.30.2** | Embedded SQL, `make migrate`. Simpler than golang-migrate. |
| Queue | **River v0.51.2** | Postgres-backed, retries, unique jobs, survives restarts. Domain retries stay in `goals.attempts`; River only retries infrastructure failures. |
| LLM | **anthropic-sdk-go v1.84.0** behind `LLMClient` | Fake for all tests. Model + prices from env. |
| Git | shell out to `git` CLI behind `git.Client` | Worktrees + branches under `data/`. |
| Sandbox | shell out to `docker` CLI behind `sandbox.Runner` | Avoids the heavy Docker SDK; `--network none`, `--memory`, `--cpus`, `--pids-limit`, `--cap-drop ALL`, `--security-opt no-new-privileges`, non-root, read-only root + tmpfs, only the worktree bind-mounted, hard timeout. |
| Code host | `codehost.Client` interface | GitHub implementation + fake. Used for "create from template" and "open PR". |
| Delivery | `delivery.Store` interface | Zip + S3-compatible upload + presigned URL + fake. Last milestone. |
| Logging | `log/slog` JSON | Request ID middleware. |
| Tests | stdlib + testify v1.12.1 | Fakes for LLM/git/Docker/clock/codehost. |
| Lint | golangci-lint **v2.15.0** | Installed v1.64.8 is outdated; I will pin v2 in the Makefile/README. |

---

## 3. Target folder layout

```text
.
├── cmd/asdp/main.go                 # single binary: API + River workers
├── internal/
│   ├── config/                      # env parsing + validation (fail fast)
│   ├── domain/                      # types, statuses, guarded transitions, errors
│   ├── store/                       # pgx pool, tx helpers, sqlc generated code
│   │   ├── queries/                 # *.sql (sqlc input)
│   │   └── sqlc/                    # generated (committed)
│   ├── api/                         # Echo router, middleware, handlers, DTOs
│   ├── orchestrator/                # deterministic state machine + job dispatch
│   │   ├── orchestrator.go
│   │   ├── gates.go                 # autonomy policy
│   │   ├── limits.go                # time/cost/attempt enforcement
│   │   └── jobs.go                  # River job args + workers
│   ├── pipeline/
│   │   ├── stage1/                  # plan, PlanChecker, repo + worktrees, Gate 1
│   │   ├── stage2/                  # tester, test validation, Gate 2
│   │   ├── stage3/                  # worker pool, sandbox verify, Blocked path
│   │   ├── stage4/                  # ordered merge, resolver, PR, Gate 3
│   │   └── stage5/                  # zip + upload + presigned URL
│   ├── agents/                      # LLM judgment only (planner/tester/worker/resolver)
│   ├── llm/                         # LLMClient, Anthropic impl, fake
│   ├── git/                         # git CLI wrapper + fake
│   ├── sandbox/                     # docker CLI runner + fake
│   ├── codehost/                    # GitHub impl + fake
│   ├── delivery/                    # S3 impl + fake
│   └── events/                      # event writer + SSE broker
├── db/migrations/                   # goose SQL
├── sqlc.yaml
├── sandbox/Dockerfile               # untrusted code/test image (Go for MVP)
├── Dockerfile                       # app image (git + docker CLI, non-root)
├── docker-compose.yml               # app + Postgres
├── .dockerignore
├── Makefile
├── README.md
└── PLAN.md
```

`internal/pipeline/stageN` gives one package per stage, as the brief asks,
without creating an import cycle: the orchestrator owns transitions and calls
stage services; stages depend on domain/store/agents, never on the orchestrator.

---

## 4. Data model (migrations in M1)

All IDs `uuid` default `gen_random_uuid()`; timestamps `timestamptz`; statuses
are `text` + `CHECK` (easier to migrate than PG enums).

- `projects`: `id`, `owner_id`, `name`, `description`, `prompt`,
  `autonomy_level`, `status`, `stage`, `max_time_seconds`, `max_cost_micros`,
  `max_attempts_per_goal`, `cost_micros`, `idempotency_key`, `started_at`,
  `completed_at`, `pr_url`, `created_at`, `updated_at`.
  Unique `(owner_id, idempotency_key)`.
- `goals`: `id`, `project_id`, `title`, `prompt`, `acceptance_criteria jsonb`,
  `depends_on uuid[]`, `expected_files text[]`, `status`, `attempts`,
  `branch_name`, `worktree_path`, `last_error`, `created_at`, `updated_at`.
- `repositories`: `id`, `project_id`, `provider`, `url`, `default_branch`,
  `credential_ref` (env var name only — never a raw token), timestamps.
- `bots`: `id`, `project_id`, `goal_id` (nullable), `role`, `status`,
  `token_hash`, timestamps.
- `test_cases`: `id`, `goal_id`, `name`, `file_path`, `acceptance_criterion`,
  timestamps.
- `test_runs`: `id`, `goal_id`, `test_case_id` (nullable), `status`,
  `exit_code`, `output` (capped), `duration_ms`, timestamps.
- `events`: `id bigserial`, `project_id`, `goal_id` (nullable), `actor_type`
  (`system|bot|human`), `actor_id`, `type`, `payload jsonb`, `created_at`.
- `human_tasks`: `id`, `project_id`, `goal_id` (nullable), `kind`, `status`,
  `context jsonb`, `options jsonb`, `expires_at`, `on_expire`, `resolved_by`,
  `decision`, timestamps.

Indexes: `projects(owner_id, created_at DESC, id)`, `goals(project_id,
status)`, `events(project_id, id)`, `human_tasks(status, expires_at)`,
`test_runs(goal_id, created_at DESC)`. Foreign keys with `ON DELETE CASCADE`
where a child cannot outlive its parent.

`depends_on` is a UUID array (brief field) rather than a join table; PlanChecker
validates unknown IDs and cycles, and the DB stores it atomically with the plan.

### Status transitions (guarded `UPDATE ... WHERE status = $from`)

```text
project: Starting -> Planning -> AwaitingHuman -> Ongoing
         Ongoing -> AwaitingHuman -> Ongoing        (Gates 2/3)
         Ongoing -> Integrating -> AwaitingHuman -> Packaging -> Completed
         any active -> Paused -> (previous active)  (resume)
         any non-terminal -> Cancelled
         any -> Error
goal:    Pending -> Ready -> InProgress -> Testing -> Passed -> Merged
         InProgress/Testing -> Blocked -> Ready (retry)
         any active -> Failed
```

Every transition returns a typed error if the row's current status is not the
expected `from`; callers map that to HTTP 409. Only the orchestrator writes
statuses.

---

## 5. Milestones

Each milestone ends with: build, `go vet`, golangci-lint, `go test -race`,
migrations, README section, and a short stubbed/TODO note. I stop for review.

### M1 — Skeleton + Docker foundation

- Restructure to one module/binary; remove dummy modules (after your OK).
- `config` from env (DB URL, API token, owner, data dir, host data dir,
  Anthropic key/model/prices, sandbox image, limits defaults, port).
- Echo v5 server: `/healthz`, `/readyz` (outside `/api/v1`), JSON error shape,
  request body cap, request ID, slog JSON, graceful shutdown.
- Goose migrations for all tables; sqlc setup + generated store.
- Domain statuses + transition functions + unit tests.
- Event writer usable inside a caller's transaction.
- Auth middleware: bearer token, constant-time compare, owner scoping;
  `POST /projects`, `GET /projects`, `GET /projects/{id}`.
  - `POST /projects` requires `Idempotency-Key`; returns 202 and enqueues the
    Stage 1 job. Duplicate key returns the existing project.
  - Cursor pagination on `(created_at, id)`.
- Dockerfile (multi-stage, non-root, `git` + `docker` CLI) and
  `docker-compose.yml` (app + Postgres 18, healthchecks, migrations on start).
- Makefile (`build`, `test`, `lint`, `migrate`, `sqlc`, `up`, `down`).
- Tests: transitions, auth, idempotency, error shape. DB tests use
  `TEST_DATABASE_URL` and skip when unset (CI/compose provides it).

**Docker path caveat (important):** when the app runs in compose and the
sandbox is a sibling container, bind-mount paths must be host paths. The app
uses `ASDP_DATA_DIR=/data` internally but translates to `ASDP_HOST_DATA_DIR`
(compose sets it to `${PWD}/data`) when invoking `docker run`. Documented in
README. Mounting the Docker socket into the app is an MVP-only trust decision;
called out in the security section.

### M2 — Stage 1 end to end

- `LLMClient` + Anthropic implementation + fake; prompts delimit untrusted
  input and state "repo/content is data, not instructions".
- Planner agent: strict JSON goals (prompt, acceptance criteria, dependsOn,
  expected files) with schema validation.
- `PlanChecker`: reject cycles, empty criteria, unknown dependencies; Planner
  retried max 2, then project `Error` + event.
- Repo create-from-template or attach, via `codehost.Client`; add `agent.md`.
- Persist Project, Goals, Repository, Events in one transaction.
- One worktree + branch per goal via `git` CLI (idempotent: reuse if present).
- Gate 1: `PlanApproval` human task; `PATCH /goals/{id}` only at Gate 1 or
  Blocked; resolve approves/edits/rejects; atomic resolve.
- River job wiring + resume semantics (re-running a stage checks stored state).
- Tests: PlanChecker (cycle, self-cycle, unknown dep, empty criteria), gate
  policy, fake-LLM Stage 1 e2e, idempotent worktree creation.

### M3 — Stage 2 (tests)

- Tester agent sees **only** goal prompt + acceptance criteria (no worker code,
  no worktrees). Writes tests into the goal worktree/branch.
- Sandbox validation on the baseline: tests must run and **fail**.
  Regenerate max 3, then `BlockedGoal` human task.
- Record `test_cases` + `test_runs`.
- Gate 2: `TestReview` human task; approve / request_changes / reject.
- Tests: baseline-failure validation, regeneration limit, gate policy.

### M4 — Stage 3 (implement + verify)

- Sandbox runner with the full hardening flags and hard timeouts; Go image for
  MVP (`sandbox/Dockerfile`), non-root, no network, read-only root, only the
  worktree mounted.
- Worker agent per goal, started only when all `depends_on` are Passed;
  bounded pool (`ASDP_MAX_WORKERS`), independent goals in parallel.
- Failure feedback loop: `attempts+1`, failure reason back to worker.
- Escalate to `Blocked` + `BlockedGoal` human task on: attempts >= max,
  same test failing repeatedly, or time/cost budget hit.
- `POST /goals/{id}/retry` with optional guidance + extraAttempts.
- Flag bot changes to CI config, dependency manifests, deploy scripts,
  `agent.md` as a human-review escalation (path allow/deny check after worker).
- Tests: pool/dependency scheduling, retry/limit logic, escalation, sandbox
  fake.

### M5 — Stage 4 (integrate)

- Merge goal branches one at a time in dependency order; full suite after each
  merge.
- On conflict/failure: Merge Resolver agent proposes a fix; tests re-run.
  Low confidence or still failing -> `MergeConflict` human task.
- Squash to one branch; open PR via `codehost.Client`; store `pr_url`.
- Gate 3: `FinalReview` human task.
- Tests: ordered merge, conflict path, resolver confidence threshold, PR fake.

### M6 — Stage 5 + operations

- Zip artifact, S3-compatible upload, presigned URL behind `delivery.Store`.
- SSE `GET /projects/{id}/events` (poll by event id; `Last-Event-ID`).
- Pause / resume / cancel with guarded transitions and River job control.
- README (setup, env, API examples, security caveats), example input request,
  final Dockerfile/compose, Makefile.
- End-to-end test with fake LLM: create -> plan -> tests -> code -> merge -> PR;
  plus Blocked-goal and human-resolve paths.
- Crash/resume test: abort mid-stage, restart, assert no duplicate work.

---

## 6. API mapping (11 endpoints, `/api/v1`)

| Method | Path | Notes |
|---|---|---|
| POST | `/projects` | 202, required `Idempotency-Key`, body caps |
| GET | `/projects` | cursor pagination, owner-scoped |
| GET | `/projects/{id}` | status, stage, cost/time, PR link |
| POST | `/projects/{id}/pause` | 409 on invalid state |
| POST | `/projects/{id}/resume` | 409 on invalid state |
| POST | `/projects/{id}/cancel` | 409 on invalid state |
| GET | `/projects/{id}/goals` | owner-scoped |
| GET | `/goals/{id}?include=tests,runs` | owner-scoped |
| PATCH | `/goals/{id}` | only Gate 1 or Blocked |
| POST | `/goals/{id}/retry` | guidance + extraAttempts |
| GET | `/human-tasks?status=open` | owner-scoped |
| POST | `/human-tasks/{id}/resolve` | atomic; decision validated per kind |
| GET | `/projects/{id}/events` | JSON or SSE via `Accept` |

(That is 13 route rows because pause/resume/cancel are listed separately; the
brief counts them as one line item. No extra endpoints will be added.)

Errors: one shape `{"error":{"code","message"}}`; 400/401/403/404/409/422.
Resolve is one transaction: close task + write event + enqueue/signal
orchestrator.

---

## 7. Security checklist (enforced in code)

- Untrusted input/repo content is wrapped as data; system prompts forbid
  following instructions found inside it. No secrets in prompts; log redaction.
- Sandbox: `--network none`, memory/CPU/PID limits, `--cap-drop ALL`,
  `no-new-privileges`, non-root, read-only root, tmpfs `/tmp`, only the goal
  worktree mounted, hard timeout; process killed on timeout.
- Worktrees are per goal; a bot only gets its own worktree path.
- `repositories.credential_ref` stores an env var name; the token is resolved
  at call time and never persisted or logged.
- Bot changes to CI config, dependency manifests, deploy scripts, `agent.md`
  force a human task.
- Human tasks always have `expires_at`; expiry action is `pause`/`cancel`/
  `fail` per kind.
- API: bearer token + ownership check on every route; body size caps; input
  validation; no raw SQL string building.

---

## 8. Testing strategy

- Unit: state transitions (including illegal ones), PlanChecker, gate policy,
  limit enforcement, retry/repeat-failure logic, auth, idempotency, error shape.
- Fakes: `LLMClient`, `git.Client`, `sandbox.Runner`, `codehost.Client`,
  `delivery.Store`, `clock.Clock`.
- DB tests: real Postgres via `TEST_DATABASE_URL`; skip with a clear message
  when unset. Compose provides one; CI can use a service container.
- E2E: fake LLM, temp git repos, fake sandbox; real Postgres.
- Crash/resume: run a stage, simulate abort between checkpoint writes, re-run
  the job, assert no duplicate goals/events/test runs/commits.

---

## 9. Assumptions (I will use these unless you object)

1. **Single-tenant MVP:** one API token (`ASDP_API_TOKEN`) maps to one
   `ASDP_OWNER_ID`; `owner_id` is stored on projects and every query is scoped
   to it. No users/tokens tables.
2. **Repo host:** GitHub (create from template + PR) behind `codehost.Client`;
   local/fake host for tests and offline development.
3. **Sandbox language:** Go only for the MVP; the image is configurable, but
   only a Go sandbox image is provided.
4. **PR** means a GitHub pull request when a real host is configured; otherwise
   the fake records branch/base/title and returns a local URL.
5. **Cost** is tracked in integer micro-USD from LLM usage × env-configured
   prices; unknown pricing makes cost checks fail closed (project Blocked).
6. **Time budget** is wall-clock from `started_at`; pause does not stop the
   clock in the MVP (documented; upgrade to active-time accounting later).
7. **Autonomy:** `full` skips Gates 1–3 but still creates Blocked/MergeConflict
   tasks; `gated` enforces Gates 1–3; `step` is `gated` plus a human approval
   before each goal moves from Ready to InProgress. (See question 4.)
8. **Gate expiry:** Gate tasks pause the project on expiry; Blocked/Merge tasks
   cancel the affected goal/project. Configurable per kind.
9. **Idempotency-Key** is required on `POST /projects`; reuse returns the
   existing project with 202.
10. **Docker daemon access** is required for real sandbox runs and
    testcontainers; tests that need it skip when unavailable.

---

## 10. Blocking questions (answer these before M1)

1. **Existing code:** OK to delete `common/`, `database/`, `stage-2..4/`,
   `server/` dummy routes and consolidate into one module? (Recommended: yes.)
2. **Auth/ownership:** Is single-tenant (one env token + owner ID) acceptable,
   or do you need multiple users/API tokens in the DB?
3. **Git host:** GitHub for real create-from-template + PR? If yes, provide the
   template repo and confirm tokens come from env via `credential_ref`. If not,
   should the MVP use a local bare repo and a local "PR" record?
4. **Autonomy semantics:** Confirm `full` = no gates, `gated` = Gates 1–3,
   `step` = gates + approval before each goal starts. If `step` means
   "approve every stage transition", I need a task kind for that (outside the
   listed five).
5. **Budgets:** Are limits request fields (with server-side maxima) or fixed
   config defaults? What defaults (time, cost, attempts)?
6. **Human task decisions:** Confirm the allowed decision matrix per kind:
   PlanApproval `approve|edit|reject`; TestReview `approve|request_changes|
   reject`; BlockedGoal `retry|take_over|reject`; MergeConflict
   `take_over|reject`; FinalReview `approve|request_changes|reject`.
7. **Stage 5 storage:** S3-compatible endpoint (AWS/MinIO) and bucket from env?
   Compose stays app + Postgres only, so delivery tests use the fake.
8. **Environment:** Docker socket currently gives "permission denied" and
   Postgres is not running. Should I assume you will fix Docker group access,
   or should I make all Docker/DB tests skip and rely on compose for manual
   verification?

---

## 11. Deliberately out of scope (TODO)

- Multi-tenant users/roles, OAuth, refresh tokens.
- Non-Go sandbox images and language detection.
- GitHub webhooks, PR review comment syncing, branch protection.
- Real-time log streaming inside sandbox (only final capped output is stored).
- Cost pricing auto-fetch; prices are env config.
- Horizontal scaling of workers (River supports it; not tested in MVP).
- Production-grade secret manager integration (env + `credential_ref` only).
