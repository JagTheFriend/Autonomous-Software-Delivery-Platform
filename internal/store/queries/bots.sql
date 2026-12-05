-- name: CreateBot :one
INSERT INTO bots (project_id, goal_id, role, status)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: FinishBot :exec
UPDATE bots SET status = $2, updated_at = now() WHERE id = $1;
