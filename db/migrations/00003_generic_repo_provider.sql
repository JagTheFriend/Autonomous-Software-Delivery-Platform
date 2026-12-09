-- +goose Up
UPDATE repositories SET provider = 'git' WHERE provider = 'github';
ALTER TABLE repositories DROP CONSTRAINT repositories_provider_check;
ALTER TABLE repositories ADD CONSTRAINT repositories_provider_check CHECK (provider IN ('git', 'local'));

-- +goose Down
UPDATE repositories SET provider = 'github' WHERE provider = 'git';
ALTER TABLE repositories DROP CONSTRAINT repositories_provider_check;
ALTER TABLE repositories ADD CONSTRAINT repositories_provider_check CHECK (provider IN ('github', 'local'));
