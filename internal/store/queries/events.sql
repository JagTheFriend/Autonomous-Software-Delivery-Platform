-- name: InsertEvent :one
INSERT INTO events (project_id, goal_id, actor_type, actor_id, type, payload)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListEvents :many
SELECT e.* FROM events e
JOIN projects p ON p.id = e.project_id
WHERE e.project_id = $1 AND p.owner_id = $2 AND e.id > $3
ORDER BY e.id
LIMIT $4;
