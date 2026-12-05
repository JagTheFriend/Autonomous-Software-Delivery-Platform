-- name: CreateRepository :one
INSERT INTO repositories (project_id, provider, url, default_branch, credential_ref)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetRepositoryByProject :one
SELECT * FROM repositories WHERE project_id = $1;

-- name: UpdateRepositoryURL :exec
UPDATE repositories SET url = $2, updated_at = now() WHERE project_id = $1;

-- name: UpsertRepository :one
INSERT INTO repositories (project_id, provider, url, default_branch)
VALUES ($1, $2, $3, $4)
ON CONFLICT (project_id) DO UPDATE
SET provider = EXCLUDED.provider, url = EXCLUDED.url,
    default_branch = EXCLUDED.default_branch, updated_at = now()
RETURNING *;
