-- name: CreateGoal :one
INSERT INTO goals (
    id, project_id, title, prompt, acceptance_criteria, depends_on,
    expected_files, status, position
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListGoals :many
SELECT g.* FROM goals g
JOIN projects p ON p.id = g.project_id
WHERE g.project_id = $1 AND p.owner_id = $2
ORDER BY g.position, g.created_at;

-- name: ListGoalsForProject :many
SELECT * FROM goals WHERE project_id = $1 ORDER BY position, created_at;

-- name: GetGoal :one
SELECT g.* FROM goals g
JOIN projects p ON p.id = g.project_id
WHERE g.id = $1 AND p.owner_id = $2;

-- name: GetGoalByID :one
SELECT * FROM goals WHERE id = $1;

-- name: GetGoalForUpdate :one
SELECT * FROM goals WHERE id = $1 FOR UPDATE;

-- name: TransitionGoalStatus :execrows
UPDATE goals
SET status = sqlc.arg('to_status'), updated_at = now()
WHERE id = sqlc.arg('id') AND status = sqlc.arg('from_status');

-- name: SetGoalWorkspace :exec
UPDATE goals SET branch_name = $2, worktree_path = $3, updated_at = now() WHERE id = $1;

-- name: IncrementGoalAttempts :one
UPDATE goals SET attempts = attempts + 1, updated_at = now() WHERE id = $1 RETURNING attempts;

-- name: SetGoalAttempts :exec
UPDATE goals SET attempts = $2, updated_at = now() WHERE id = $1;

-- name: SetGoalLastError :exec
UPDATE goals SET last_error = $2, updated_at = now() WHERE id = $1;

-- name: UpdateGoalPlan :exec
UPDATE goals
SET title = $2, prompt = $3, acceptance_criteria = $4, expected_files = $5, updated_at = now()
WHERE id = $1;

-- name: ResetGoalForRetry :execrows
UPDATE goals
SET status = 'Ready', attempts = 0, last_error = NULL, updated_at = now()
WHERE id = $1 AND status = 'Blocked';

-- name: AddGoalExtraAttempts :exec
UPDATE goals SET extra_attempts = extra_attempts + $2, updated_at = now() WHERE id = $1;

-- name: SetGoalGuidance :exec
UPDATE goals SET guidance = $2, updated_at = now() WHERE id = $1;

-- name: ListGoalsByStatus :many
SELECT * FROM goals WHERE project_id = $1 AND status = $2 ORDER BY position, created_at;

-- name: CountGoalsByStatus :one
SELECT count(*) FROM goals WHERE project_id = $1 AND status = $2;

-- name: MarkGoalFailed :execrows
UPDATE goals SET status = 'Failed', updated_at = now()
WHERE id = $1 AND status IN ('Pending', 'Ready', 'Blocked', 'Passed');

-- name: ResetGoalsForTests :exec
UPDATE goals
SET status = 'Pending', attempts = 0, last_error = NULL, updated_at = now()
WHERE project_id = $1 AND status IN ('Pending', 'Ready', 'Passed');
