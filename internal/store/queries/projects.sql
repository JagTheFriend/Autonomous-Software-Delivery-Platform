-- name: CreateProject :one
INSERT INTO projects (
    owner_id, name, description, prompt, autonomy_level, status, stage,
    max_time_seconds, max_cost_micros, max_attempts_per_goal,
    idempotency_key, request_hash, started_at
) VALUES (
    $1, $2, $3, $4, $5, 'Starting', 1,
    $6, $7, $8,
    $9, $10, now()
)
ON CONFLICT (owner_id, idempotency_key) DO NOTHING
RETURNING *;

-- name: GetProject :one
SELECT * FROM projects WHERE id = $1 AND owner_id = $2;

-- name: GetProjectByIdempotencyKey :one
SELECT * FROM projects WHERE owner_id = $1 AND idempotency_key = $2;

-- name: ListProjects :many
SELECT * FROM projects
WHERE owner_id = $1
ORDER BY created_at DESC, id DESC
LIMIT $2;

-- name: ListProjectsAfter :many
SELECT * FROM projects
WHERE owner_id = sqlc.arg('owner_id')
  AND (created_at, id) < (sqlc.arg('cursor_created_at')::timestamptz, sqlc.arg('cursor_id')::uuid)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('page_limit');

-- name: TransitionProjectStatus :execrows
UPDATE projects
SET status = sqlc.arg('to_status'), updated_at = now()
WHERE id = sqlc.arg('id') AND status = sqlc.arg('from_status');

-- name: TransitionGoalStatus :execrows
UPDATE goals
SET status = sqlc.arg('to_status'), updated_at = now()
WHERE id = sqlc.arg('id') AND status = sqlc.arg('from_status');

-- name: CreateRepository :one
INSERT INTO repositories (project_id, provider, url, default_branch)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: InsertEvent :one
INSERT INTO events (project_id, goal_id, actor_type, actor_id, type, payload)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;
