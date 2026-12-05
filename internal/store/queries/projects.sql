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

-- name: GetProjectByID :one
SELECT * FROM projects WHERE id = $1;

-- name: GetProjectForUpdate :one
SELECT * FROM projects WHERE id = $1 AND owner_id = $2 FOR UPDATE;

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

-- name: SetProjectStage :exec
UPDATE projects SET stage = $2, updated_at = now() WHERE id = $1;

-- name: PauseProject :execrows
UPDATE projects
SET paused_from_status = status, status = 'Paused', paused_at = now(), updated_at = now()
WHERE id = $1 AND owner_id = $2
  AND status NOT IN ('Completed', 'Error', 'Cancelled', 'Paused');

-- name: ResumeProject :execrows
UPDATE projects
SET status = paused_from_status,
    paused_from_status = NULL,
    paused_seconds = paused_seconds + COALESCE(EXTRACT(EPOCH FROM (now() - paused_at))::bigint, 0),
    paused_at = NULL,
    updated_at = now()
WHERE id = $1 AND owner_id = $2 AND status = 'Paused' AND paused_from_status IS NOT NULL;

-- name: CancelProject :execrows
UPDATE projects
SET status = 'Cancelled', completed_at = now(), updated_at = now()
WHERE id = $1 AND owner_id = $2 AND status NOT IN ('Completed', 'Error', 'Cancelled');

-- name: AddProjectCost :one
UPDATE projects
SET cost_micros = cost_micros + $2, updated_at = now()
WHERE id = $1
RETURNING cost_micros;

-- name: SetProjectPRURL :exec
UPDATE projects SET pr_url = $2, updated_at = now() WHERE id = $1;

-- name: SetProjectArtifact :exec
UPDATE projects SET artifact_url = $2, updated_at = now() WHERE id = $1;

-- name: CompleteProject :execrows
UPDATE projects
SET status = 'Completed', completed_at = now(), updated_at = now()
WHERE id = $1 AND status = 'Packaging';

-- name: FailProject :execrows
UPDATE projects
SET status = 'Error', last_error = $2, completed_at = now(), updated_at = now()
WHERE id = $1 AND status NOT IN ('Completed', 'Error', 'Cancelled');

-- name: PauseProjectSystem :execrows
UPDATE projects
SET paused_from_status = status, status = 'Paused', paused_at = now(), updated_at = now()
WHERE id = $1 AND status NOT IN ('Completed', 'Error', 'Cancelled', 'Paused');

-- name: CancelProjectSystem :execrows
UPDATE projects
SET status = 'Cancelled', completed_at = now(), updated_at = now()
WHERE id = $1 AND status NOT IN ('Completed', 'Error', 'Cancelled');
