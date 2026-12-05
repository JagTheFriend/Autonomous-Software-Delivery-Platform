-- name: CreateTestCase :one
INSERT INTO test_cases (goal_id, name, file_path, acceptance_criterion)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListTestCases :many
SELECT * FROM test_cases WHERE goal_id = $1 ORDER BY created_at;

-- name: CreateTestRun :one
INSERT INTO test_runs (goal_id, test_case_id, status, exit_code, output, duration_ms)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListTestRuns :many
SELECT * FROM test_runs WHERE goal_id = $1 ORDER BY created_at DESC LIMIT $2;

-- name: DeleteTestCasesForProject :exec
DELETE FROM test_cases
WHERE goal_id IN (SELECT id FROM goals WHERE project_id = $1);
