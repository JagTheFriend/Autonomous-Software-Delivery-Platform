-- +goose Up
ALTER TABLE projects DROP COLUMN pr_url;

-- +goose Down
ALTER TABLE projects ADD COLUMN pr_url text;
