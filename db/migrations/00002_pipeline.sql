-- +goose Up
ALTER TABLE projects
    ADD COLUMN artifact_url text,
    ADD COLUMN paused_at timestamptz,
    ADD COLUMN paused_seconds bigint NOT NULL DEFAULT 0 CHECK (paused_seconds >= 0),
    ADD COLUMN last_error text;

ALTER TABLE goals
    ADD COLUMN position integer NOT NULL DEFAULT 0,
    ADD COLUMN extra_attempts integer NOT NULL DEFAULT 0 CHECK (extra_attempts >= 0),
    ADD COLUMN guidance text NOT NULL DEFAULT '';

ALTER TABLE human_tasks DROP CONSTRAINT human_tasks_kind_check;
ALTER TABLE human_tasks ADD CONSTRAINT human_tasks_kind_check CHECK (kind IN (
    'PlanApproval', 'GoalApproval', 'TestReview', 'BlockedGoal', 'MergeConflict', 'FinalReview'
));

-- +goose Down
ALTER TABLE human_tasks DROP CONSTRAINT human_tasks_kind_check;
ALTER TABLE human_tasks ADD CONSTRAINT human_tasks_kind_check CHECK (kind IN (
    'PlanApproval', 'TestReview', 'BlockedGoal', 'MergeConflict', 'FinalReview'
));
ALTER TABLE goals DROP COLUMN guidance, DROP COLUMN extra_attempts, DROP COLUMN position;
ALTER TABLE projects
    DROP COLUMN last_error,
    DROP COLUMN paused_seconds,
    DROP COLUMN paused_at,
    DROP COLUMN artifact_url;
