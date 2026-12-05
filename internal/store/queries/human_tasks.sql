-- name: CreateHumanTask :one
INSERT INTO human_tasks (project_id, goal_id, kind, context, options, expires_at, on_expire)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetHumanTask :one
SELECT t.* FROM human_tasks t
JOIN projects p ON p.id = t.project_id
WHERE t.id = $1 AND p.owner_id = $2;

-- name: GetHumanTaskForUpdate :one
SELECT * FROM human_tasks WHERE id = $1 FOR UPDATE;

-- name: ListHumanTasks :many
SELECT t.* FROM human_tasks t
JOIN projects p ON p.id = t.project_id
WHERE p.owner_id = $1 AND ($2::text = '' OR t.status = $2)
ORDER BY t.created_at DESC
LIMIT $3;

-- name: ResolveHumanTask :execrows
UPDATE human_tasks
SET status = 'resolved', resolved_by = $2, decision = $3, updated_at = now()
WHERE id = $1 AND status = 'open';

-- name: GetOpenHumanTask :one
SELECT * FROM human_tasks
WHERE project_id = $1 AND kind = $2 AND status = 'open'
ORDER BY created_at DESC
LIMIT 1;

-- name: GetOpenHumanTaskForGoal :one
SELECT * FROM human_tasks
WHERE project_id = $1 AND goal_id = $2 AND kind = $3 AND status = 'open'
ORDER BY created_at DESC
LIMIT 1;

-- name: HasResolvedGoalApproval :one
SELECT EXISTS(
    SELECT 1 FROM human_tasks
    WHERE project_id = $1 AND goal_id = $2 AND kind = 'GoalApproval'
      AND status = 'resolved' AND decision = 'approve'
);

-- name: ExpireHumanTasks :many
UPDATE human_tasks
SET status = 'expired', updated_at = now()
WHERE status = 'open' AND expires_at < now()
RETURNING *;

-- name: CancelOpenHumanTasks :exec
UPDATE human_tasks
SET status = 'cancelled', updated_at = now()
WHERE project_id = $1 AND status = 'open';

-- name: GetHumanTaskForUpdateOwned :one
SELECT t.* FROM human_tasks t
JOIN projects p ON p.id = t.project_id
WHERE t.id = $1 AND p.owner_id = $2
FOR UPDATE OF t;

-- name: ResolveOpenTasksForGoal :exec
UPDATE human_tasks
SET status = 'resolved', resolved_by = $3, decision = $4, updated_at = now()
WHERE project_id = $1 AND goal_id = $2 AND status = 'open';
