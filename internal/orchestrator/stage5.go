package orchestrator

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store/sqlc"
)

func (e *Engine) runStage5(ctx context.Context, p domain.Project) error {
	switch p.Status {
	case domain.ProjectOngoing:
		ok, err := e.transitionProject(ctx, p.ID, domain.ProjectOngoing, domain.ProjectPackaging)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		p.Status = domain.ProjectPackaging
	case domain.ProjectPackaging:
	default:
		return nil
	}

	repoDir := e.repoDir(p.ID)
	artifactDir := filepath.Join(e.cfg.DataDir, "artifacts")
	if err := e.ensureDir(artifactDir); err != nil {
		return e.failProject(ctx, p.ID, err.Error())
	}
	zipPath := filepath.Join(artifactDir, p.ID.String()+".zip")
	if err := zipDir(repoDir, zipPath); err != nil {
		return e.failProject(ctx, p.ID, "create artifact failed: "+err.Error())
	}

	url := zipPath
	if e.delivery != nil {
		data, err := os.ReadFile(zipPath) //nolint:gosec // zipPath is built from the data dir and project ID
		if err != nil {
			return e.failProject(ctx, p.ID, "read artifact failed: "+err.Error())
		}
		key := "artifacts/" + p.ID.String() + ".zip"
		uploaded, err := e.delivery.Upload(ctx, key, data, "application/zip")
		if err != nil {
			return e.failProject(ctx, p.ID, "artifact upload failed: "+err.Error())
		}
		url = uploaded
		if err := e.writeEvent(ctx, p.ID, nil, domain.EventArtifactUploaded, map[string]any{"key": key}); err != nil {
			return err
		}
	}

	err := e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		if err := q.SetProjectArtifact(ctx, sqlc.SetProjectArtifactParams{ID: p.ID, ArtifactUrl: &url}); err != nil {
			return fmt.Errorf("store artifact url: %w", err)
		}
		rows, err := q.CompleteProject(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("complete project: %w", err)
		}
		if rows == 0 {
			return nil
		}
		return e.writeEventTx(ctx, q, p.ID, nil, domain.EventProjectCompleted, map[string]any{
			"artifact_url": url,
		})
	})
	if err != nil {
		return err
	}
	e.log.Info("project completed", "project_id", p.ID, "artifact", url)
	return nil
}

func zipDir(root, dest string) error {
	out, err := os.Create(dest) //nolint:gosec // dest is built from the data dir and project ID
	if err != nil {
		return fmt.Errorf("create zip: %w", err)
	}
	defer func() { _ = out.Close() }()

	zw := zip.NewWriter(out)
	walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > 64<<20 {
			return fmt.Errorf("file %s is too large to package", rel)
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		f, err := os.Open(path) //nolint:gosec // path is built from the data dir and artifact name
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = io.Copy(w, f)
		return err
	})
	if walkErr != nil {
		_ = zw.Close()
		return walkErr
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("close zip: %w", err)
	}
	return nil
}
