package orchestrator

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

func (e *Engine) runStage2(ctx context.Context, p domain.Project) error {
	if p.Status == domain.ProjectAwaitingHuman {
		return nil
	}
	if p.Status == domain.ProjectPlanning {
		ok, err := e.transitionProject(ctx, p.ID, domain.ProjectPlanning, domain.ProjectOngoing)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		p.Status = domain.ProjectOngoing
	}
	if p.Status != domain.ProjectOngoing {
		return nil
	}
	repo, err := e.ensureRepo(ctx, p)
	if err != nil {
		return e.failProject(ctx, p.ID, "repository setup failed: "+err.Error())
	}

	rows, err := e.store.Queries.ListGoalsForProject(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("list goals: %w", err)
	}
	for _, row := range rows {
		g := store.GoalFromRow(row)
		if g.Status != domain.GoalPending && g.Status != domain.GoalReady {
			continue
		}
		g, err = e.ensureWorktree(ctx, p, g)
		if err != nil {
			return e.failProject(ctx, p.ID, "worktree setup failed: "+err.Error())
		}
		existing, err := e.store.Queries.ListTestCases(ctx, g.ID)
		if err != nil {
			return fmt.Errorf("list test cases: %w", err)
		}
		if len(existing) > 0 {
			if g.Status == domain.GoalPending {
				if _, err := e.transitionGoal(ctx, g.ID, domain.GoalPending, domain.GoalReady); err != nil {
					return err
				}
			}
			continue
		}
		// Tests were rejected or never written; start from the base branch so
		// stale test commits cannot influence the new baseline.
		base := repo.DefaultBranch
		if base == "" {
			base = "main"
		}
		if err := e.git.ResetHard(ctx, g.WorktreePath, base); err != nil {
			return e.failProject(ctx, p.ID, "reset test worktree: "+err.Error())
		}

		specs, err := e.baselineTests(ctx, p, g)
		if err != nil {
			return err
		}
		if specs == nil {
			return e.goalBlocked(ctx, p, g, "tester could not produce a failing baseline after retries")
		}
		if err := e.git.CommitAll(ctx, g.WorktreePath, "test: add baseline tests for "+g.Title); err != nil {
			return e.failProject(ctx, p.ID, "commit tests failed: "+err.Error())
		}
		for _, spec := range specs {
			if _, err := e.store.Queries.CreateTestCase(ctx, sqlc.CreateTestCaseParams{
				GoalID:              g.ID,
				Name:                spec.Name,
				FilePath:            spec.FilePath,
				AcceptanceCriterion: spec.AcceptanceCriterion,
			}); err != nil {
				return fmt.Errorf("create test case: %w", err)
			}
		}
		if g.Status == domain.GoalPending {
			if _, err := e.transitionGoal(ctx, g.ID, domain.GoalPending, domain.GoalReady); err != nil {
				return err
			}
		}
		if err := e.writeEvent(ctx, p.ID, &g.ID, domain.EventGoalTestsWritten, map[string]any{
			"tests": len(specs),
		}); err != nil {
			return err
		}
	}

	rows, err = e.store.Queries.ListGoalsForProject(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("reload goals: %w", err)
	}
	for _, row := range rows {
		if domain.GoalStatus(row.Status) == domain.GoalBlocked {
			return nil
		}
	}

	err = e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		if err := q.SetProjectStage(ctx, sqlc.SetProjectStageParams{ID: p.ID, Stage: 3}); err != nil {
			return fmt.Errorf("set project stage: %w", err)
		}
		if e.requireGate(p.Autonomy) {
			rows, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
				ID:         p.ID,
				FromStatus: string(domain.ProjectOngoing),
				ToStatus:   string(domain.ProjectAwaitingHuman),
			})
			if err != nil {
				return fmt.Errorf("pause for test review: %w", err)
			}
			if rows == 0 {
				return nil
			}
			_, err = e.createTask(ctx, q, p, domain.TaskTestReview, nil, map[string]any{
				"project": p.Name,
			}, []string{"approve", "request_changes", "reject"}, "pause")
			return err
		}
		return e.queue.EnqueueStage(ctx, tx, 3, p.ID)
	})
	if err != nil {
		return err
	}
	return errStop
}

func (e *Engine) baselineTests(ctx context.Context, p domain.Project, g domain.Goal) ([]agents.TestSpec, error) {
	var lastErr error
	for attempt := 0; attempt <= e.cfg.TestRegens; attempt++ {
		specs, usage, err := e.tester.WriteTests(ctx, p, g)
		if err := e.addUsage(ctx, p, usage.CostMicros); err != nil {
			return nil, err
		}
		if err != nil {
			lastErr = err
			continue
		}
		changes := make([]agents.FileChange, len(specs))
		for i, spec := range specs {
			changes[i] = agents.FileChange{Path: spec.FilePath, Content: spec.Content}
		}
		if err := writeFiles(g.WorktreePath, changes); err != nil {
			return nil, fmt.Errorf("write tests: %w", err)
		}
		res, err := e.runSandbox(ctx, g.WorktreePath, goTestCommand())
		if err != nil {
			return nil, err
		}
		if err := e.recordTestRun(ctx, g.ID, res, nil); err != nil {
			return nil, err
		}
		if !res.TimedOut && res.ExitCode == 1 {
			return specs, nil
		}
		lastErr = fmt.Errorf("baseline tests exited %d: %s", res.ExitCode, truncate(res.Output, 2<<10))
		if err := e.git.Clean(ctx, g.WorktreePath); err != nil {
			return nil, err
		}
	}
	e.log.Warn("tester baseline rejected", "project_id", p.ID, "goal_id", g.ID, "error", lastErr)
	return nil, nil
}

var _ = errors.Is
