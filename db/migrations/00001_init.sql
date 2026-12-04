-- +goose Up
CREATE TABLE projects (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id text NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    prompt text NOT NULL,
    autonomy_level text NOT NULL CHECK (autonomy_level IN ('full', 'gated', 'step')),
    status text NOT NULL DEFAULT 'Starting' CHECK (status IN (
        'Starting', 'Planning', 'AwaitingHuman', 'Ongoing', 'Integrating',
        'Packaging', 'Completed', 'Paused', 'Error', 'Cancelled'
    )),
    stage smallint NOT NULL DEFAULT 1 CHECK (stage BETWEEN 1 AND 5),
    max_time_seconds bigint NOT NULL CHECK (max_time_seconds > 0),
    max_cost_micros bigint NOT NULL CHECK (max_cost_micros >= 0),
    max_attempts_per_goal bigint NOT NULL CHECK (max_attempts_per_goal > 0),
    cost_micros bigint NOT NULL DEFAULT 0 CHECK (cost_micros >= 0),
    idempotency_key text NOT NULL,
    request_hash text NOT NULL,
    paused_from_status text,
    started_at timestamptz,
    completed_at timestamptz,
    pr_url text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, idempotency_key)
);

CREATE INDEX projects_owner_created_idx ON projects (owner_id, created_at DESC, id);

CREATE TABLE goals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title text NOT NULL,
    prompt text NOT NULL,
    acceptance_criteria jsonb NOT NULL CHECK (jsonb_typeof(acceptance_criteria) = 'array'),
    depends_on uuid[] NOT NULL DEFAULT '{}',
    expected_files text[] NOT NULL DEFAULT '{}',
    status text NOT NULL DEFAULT 'Pending' CHECK (status IN (
        'Pending', 'Ready', 'InProgress', 'Testing', 'Passed', 'Merged', 'Blocked', 'Failed'
    )),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    branch_name text NOT NULL DEFAULT '',
    worktree_path text NOT NULL DEFAULT '',
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX goals_project_status_idx ON goals (project_id, status);

CREATE TABLE repositories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    provider text NOT NULL CHECK (provider IN ('github', 'local')),
    url text NOT NULL,
    default_branch text NOT NULL DEFAULT 'main',
    credential_ref text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id)
);

CREATE TABLE bots (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    goal_id uuid REFERENCES goals(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('planner', 'tester', 'worker', 'merge_resolver')),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'done', 'failed')),
    token_hash text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX bots_project_idx ON bots (project_id);

CREATE TABLE test_cases (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    goal_id uuid NOT NULL REFERENCES goals(id) ON DELETE CASCADE,
    name text NOT NULL,
    file_path text NOT NULL,
    acceptance_criterion text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX test_cases_goal_idx ON test_cases (goal_id);

CREATE TABLE test_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    goal_id uuid NOT NULL REFERENCES goals(id) ON DELETE CASCADE,
    test_case_id uuid REFERENCES test_cases(id) ON DELETE SET NULL,
    status text NOT NULL CHECK (status IN ('passed', 'failed', 'error')),
    exit_code integer,
    output text,
    duration_ms bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX test_runs_goal_created_idx ON test_runs (goal_id, created_at DESC);

CREATE TABLE events (
    id bigserial PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    goal_id uuid REFERENCES goals(id) ON DELETE CASCADE,
    actor_type text NOT NULL CHECK (actor_type IN ('system', 'bot', 'human')),
    actor_id text NOT NULL DEFAULT '',
    type text NOT NULL,
    payload jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX events_project_id_idx ON events (project_id, id);

CREATE TABLE human_tasks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    goal_id uuid REFERENCES goals(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN (
        'PlanApproval', 'TestReview', 'BlockedGoal', 'MergeConflict', 'FinalReview'
    )),
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'expired', 'cancelled')),
    context jsonb NOT NULL DEFAULT '{}',
    options jsonb NOT NULL DEFAULT '[]',
    expires_at timestamptz NOT NULL,
    on_expire text NOT NULL DEFAULT 'pause' CHECK (on_expire IN ('pause', 'cancel', 'fail')),
    resolved_by text,
    decision text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX human_tasks_status_expires_idx ON human_tasks (status, expires_at);
CREATE INDEX human_tasks_project_idx ON human_tasks (project_id);

-- +goose Down
DROP TABLE IF EXISTS human_tasks;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS test_runs;
DROP TABLE IF EXISTS test_cases;
DROP TABLE IF EXISTS bots;
DROP TABLE IF EXISTS repositories;
DROP TABLE IF EXISTS goals;
DROP TABLE IF EXISTS projects;
