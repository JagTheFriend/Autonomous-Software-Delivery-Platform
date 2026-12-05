package orchestrator

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/codehost"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

const integrationBranch = "asdp/integration"

func (e *Engine) runStage4(ctx context.Context, p domain.Project) error {
	if p.Status == domain.ProjectAwaitingHuman {
		return nil
	}
	if p.Status == domain.ProjectOngoing {
		ok, err := e.transitionProject(ctx, p.ID, domain.ProjectOngoing, domain.ProjectIntegrating)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		p.Status = domain.ProjectIntegrating
	}
	if p.Status != domain.ProjectIntegrating {
		return nil
	}

	repo, err := e.ensureRepo(ctx, p)
	if err != nil {
		return e.failProject(ctx, p.ID, "repository setup failed: "+err.Error())
	}
	repoDir := e.repoDir(p.ID)
	base := repo.DefaultBranch
	if base == "" {
		base = "main"
	}
	if err := e.git.ResetHard(ctx, repoDir, base); err != nil {
		return e.failProject(ctx, p.ID, "reset integration branch: "+err.Error())
	}
	if err := e.git.CreateBranch(ctx, repoDir, integrationBranch); err != nil {
		return e.failProject(ctx, p.ID, "create integration branch: "+err.Error())
	}

	rows, err := e.store.Queries.ListGoalsForProject(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("list goals: %w", err)
	}
	for _, row := range rows {
		g := store.GoalFromRow(row)
		switch g.Status {
		case domain.GoalMerged:
			continue
		case domain.GoalFailed:
			return e.failProject(ctx, p.ID, fmt.Sprintf("goal %q failed; cannot integrate", g.Title))
		case domain.GoalPassed:
		default:
			return nil
		}
		if g.BranchName == "" {
			return e.escalateMerge(ctx, p, g, "goal has no branch to merge")
		}

		if _, err := e.git.Merge(ctx, repoDir, g.BranchName, "merge: "+g.Title); err != nil {
			if resolveErr := e.resolveConflict(ctx, p, g, repoDir); resolveErr != nil {
				return resolveErr
			}
		}

		res, err := e.runSandbox(ctx, repoDir, []string{"sh", "-lc", "go test ./..."})
		if err != nil {
			return e.failProject(ctx, p.ID, "sandbox failed: "+err.Error())
		}
		if !res.Passed() {
			if resolveErr := e.resolveTestFailure(ctx, p, g, repoDir, res.Output); resolveErr != nil {
				return resolveErr
			}
			res, err = e.runSandbox(ctx, repoDir, []string{"sh", "-lc", "go test ./..."})
			if err != nil {
				return e.failProject(ctx, p.ID, "sandbox failed: "+err.Error())
			}
			if !res.Passed() {
				return e.escalateMerge(ctx, p, g, "tests failed after merge: "+truncate(res.Output, 2<<10))
			}
		}
		if err := e.recordTestRun(ctx, g.ID, res, nil); err != nil {
			return err
		}
		ok, err := e.transitionGoal(ctx, g.ID, domain.GoalPassed, domain.GoalMerged)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if err := e.writeEvent(ctx, p.ID, &g.ID, domain.EventGoalMerged, map[string]any{
			"title": g.Title,
		}); err != nil {
			return err
		}
	}

	if err := e.publishIntegration(ctx, p, repo, repoDir); err != nil {
		e.log.Warn("integration publish failed", "project_id", p.ID, "error", err)
	}

	if e.requireGate(p.Autonomy) {
		return e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
			if err := q.SetProjectStage(ctx, sqlc.SetProjectStageParams{ID: p.ID, Stage: 5}); err != nil {
				return fmt.Errorf("set project stage: %w", err)
			}
			if _, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
				ID:         p.ID,
				FromStatus: string(domain.ProjectIntegrating),
				ToStatus:   string(domain.ProjectAwaitingHuman),
			}); err != nil {
				return fmt.Errorf("pause for final review: %w", err)
			}
			if _, err := e.createTask(ctx, q, p, domain.TaskFinalReview, nil, map[string]any{
				"project": p.Name,
				"pr_url":  p.PRURL,
			}, []string{"approve", "request_changes", "reject"}, "pause"); err != nil {
				return err
			}
			return nil
		})
	}

	return e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		if _, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
			ID:         p.ID,
			FromStatus: string(domain.ProjectIntegrating),
			ToStatus:   string(domain.ProjectPackaging),
		}); err != nil {
			return fmt.Errorf("transition to packaging: %w", err)
		}
		if err := q.SetProjectStage(ctx, sqlc.SetProjectStageParams{ID: p.ID, Stage: 5}); err != nil {
			return fmt.Errorf("set project stage: %w", err)
		}
		return e.queue.EnqueueStage(ctx, tx, 5, p.ID)
	})
}

func (e *Engine) resolveConflict(ctx context.Context, p domain.Project, g domain.Goal, repoDir string) error {
	files, err := e.git.ConflictedFiles(ctx, repoDir)
	if err != nil {
		return e.escalateMerge(ctx, p, g, "could not list merge conflicts: "+err.Error())
	}
	if len(files) == 0 {
		return e.escalateMerge(ctx, p, g, "merge failed without conflicted files")
	}
	contents := make(map[string]string, len(files))
	for _, f := range files {
		raw, err := readRepoFile(repoDir, f)
		if err != nil {
			raw = ""
		}
		contents[f] = raw
	}
	changes, summary, usage, err := e.resolver.Resolve(ctx, agents.ResolveInput{
		Project:  p,
		Goal:     g,
		Conflict: "merge conflict in: " + strings.Join(files, ", "),
		Files:    contents,
	})
	if err := e.addUsage(ctx, p, usage.CostMicros); err != nil {
		return err
	}
	if err != nil || len(changes) == 0 {
		_ = e.git.AbortMerge(ctx, repoDir)
		reason := "merge resolver produced no fix"
		if err != nil {
			reason = "merge resolver failed: " + err.Error()
		} else if summary != "" {
			reason = summary
		}
		return e.escalateMerge(ctx, p, g, reason)
	}
	if err := writeFiles(repoDir, changes); err != nil {
		_ = e.git.AbortMerge(ctx, repoDir)
		return e.escalateMerge(ctx, p, g, "could not write resolver output: "+err.Error())
	}
	if err := e.git.ResolveConflicts(ctx, repoDir); err != nil {
		return e.escalateMerge(ctx, p, g, "could not commit merge resolution: "+err.Error())
	}
	if err := e.writeEvent(ctx, p.ID, &g.ID, domain.EventMergeConflict, map[string]any{
		"resolved": true,
		"files":    files,
	}); err != nil {
		return err
	}
	return nil
}

func (e *Engine) resolveTestFailure(ctx context.Context, p domain.Project, g domain.Goal, repoDir, output string) error {
	changes, _, usage, err := e.resolver.Resolve(ctx, agents.ResolveInput{
		Project:  p,
		Goal:     g,
		Conflict: "post-merge tests failed:\n" + truncate(output, 4<<10),
		Files:    e.expectedFileContents(repoDir, g.ExpectedFiles),
	})
	if err := e.addUsage(ctx, p, usage.CostMicros); err != nil {
		return err
	}
	if err != nil || len(changes) == 0 {
		return nil
	}
	if err := writeFiles(repoDir, changes); err != nil {
		return nil
	}
	if err := e.git.CommitAll(ctx, repoDir, "fix: resolve post-merge test failure"); err != nil {
		return nil
	}
	return nil
}

func (e *Engine) expectedFileContents(root string, paths []string) map[string]string {
	out := make(map[string]string, len(paths))
	for _, path := range paths {
		if content, err := readRepoFile(root, path); err == nil {
			out[path] = content
		}
	}
	if len(out) == 0 {
		if raw, err := readRepoFile(root, "go.mod"); err == nil {
			out["go.mod"] = raw
		}
	}
	return out
}

func (e *Engine) escalateMerge(ctx context.Context, p domain.Project, g domain.Goal, reason string) error {
	err := e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		if p.Status != domain.ProjectAwaitingHuman {
			if _, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
				ID:         p.ID,
				FromStatus: string(p.Status),
				ToStatus:   string(domain.ProjectAwaitingHuman),
			}); err != nil {
				return fmt.Errorf("pause for merge conflict: %w", err)
			}
		}
		if _, err := e.createTask(ctx, q, p, domain.TaskMergeConflict, &g.ID, map[string]any{
			"goal":   g.Title,
			"branch": g.BranchName,
			"reason": reason,
		}, []string{"retry", "skip", "cancel"}, "fail"); err != nil {
			return err
		}
		return e.writeEventTx(ctx, q, p.ID, &g.ID, domain.EventMergeConflict, map[string]any{
			"reason": reason,
		})
	})
	if err != nil {
		return err
	}
	return errStop
}

func (e *Engine) publishIntegration(ctx context.Context, p domain.Project, repo domain.Repository, repoDir string) error {
	if e.codehost == nil || !e.git.HasRemote(ctx, repoDir) {
		return nil
	}
	if e.cfg.GitHubToken != "" {
		if err := e.git.Push(ctx, repoDir, integrationBranch, e.cfg.GitHubToken); err != nil {
			return err
		}
	}
	base := repo.DefaultBranch
	if base == "" {
		base = "main"
	}
	url, err := e.codehost.OpenPR(ctx, codehostRepo(repo.URL, base), integrationBranch, base, "ASDP: "+p.Name, "Automated delivery by ASDP.")
	if err != nil {
		return err
	}
	if err := e.store.Queries.SetProjectPRURL(ctx, sqlc.SetProjectPRURLParams{ID: p.ID, PrUrl: &url}); err != nil {
		return fmt.Errorf("store pull request url: %w", err)
	}
	return e.writeEvent(ctx, p.ID, nil, domain.EventPullRequestOpened, map[string]any{"url": url})
}

func codehostRepo(rawURL, defaultBranch string) codehost.Repo {
	owner, name := "", ""
	if u, err := url.Parse(rawURL); err == nil {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 {
			owner = parts[0]
			name = strings.TrimSuffix(parts[1], ".git")
		}
	}
	return codehost.Repo{Owner: owner, Name: name, URL: rawURL, DefaultBranch: defaultBranch}
}
