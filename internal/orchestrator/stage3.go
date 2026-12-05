package orchestrator

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

func (e *Engine) runStage3(ctx context.Context, p domain.Project) error {
	if p.Status != domain.ProjectOngoing {
		return nil
	}

	rows, err := e.store.Queries.ListGoalsForProject(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("list goals: %w", err)
	}
	if len(rows) == 0 {
		return e.failProject(ctx, p.ID, "no goals to implement")
	}

	if p.Autonomy == domain.AutonomyStep {
		for _, row := range rows {
			g := store.GoalFromRow(row)
			if g.Status != domain.GoalReady {
				continue
			}
			approved, err := e.store.Queries.HasResolvedGoalApproval(ctx, sqlc.HasResolvedGoalApprovalParams{
				ProjectID: p.ID,
				GoalID:    &g.ID,
			})
			if err != nil {
				return fmt.Errorf("check goal approval: %w", err)
			}
			if approved {
				continue
			}
			return e.stopForGate(ctx, p, domain.TaskGoalApproval, &g.ID, map[string]any{
				"goal":   g.Title,
				"prompt": g.Prompt,
			}, []string{"approve", "reject"})
		}
	}

	goals := make([]domain.Goal, len(rows))
	for i, row := range rows {
		goals[i] = store.GoalFromRow(row)
	}
	byID := make(map[uuid.UUID]domain.Goal, len(goals))
	for _, g := range goals {
		byID[g.ID] = g
	}
	// A skipped/failed goal makes every transitive dependent unbuildable.
	for changed := true; changed; {
		changed = false
		for _, g := range goals {
			if g.Status == domain.GoalFailed {
				continue
			}
			for _, dep := range g.DependsOn {
				if byID[dep].Status == domain.GoalFailed {
					if _, err := e.store.Queries.MarkGoalFailed(ctx, g.ID); err != nil {
						return fmt.Errorf("fail dependent goal: %w", err)
					}
					g.Status = domain.GoalFailed
					byID[g.ID] = g
					changed = true
					break
				}
			}
		}
	}
	depsPassed := func(g domain.Goal) bool {
		for _, dep := range g.DependsOn {
			d := byID[dep]
			if d.Status != domain.GoalPassed && d.Status != domain.GoalMerged {
				return false
			}
		}
		return true
	}

	for _, g := range goals {
		if domain.IsGoalTerminal(g.Status) || g.Status == domain.GoalBlocked {
			continue
		}
		if g.Status != domain.GoalReady && g.Status != domain.GoalInProgress && g.Status != domain.GoalTesting {
			continue
		}
		if !depsPassed(g) {
			continue
		}
		updated, err := e.implementGoal(ctx, p, g)
		if err != nil {
			return err
		}
		byID[g.ID] = updated
		if updated.Status == domain.GoalBlocked {
			return nil
		}
	}

	// Reload from the database so the final check sees every goal's state.
	rows, err = e.store.Queries.ListGoalsForProject(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("reload goals: %w", err)
	}
	for _, row := range rows {
		switch domain.GoalStatus(row.Status) {
		case domain.GoalPassed, domain.GoalMerged, domain.GoalFailed:
		case domain.GoalBlocked:
			return nil
		default:
			return nil
		}
	}

	return e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		if err := q.SetProjectStage(ctx, sqlc.SetProjectStageParams{ID: p.ID, Stage: 4}); err != nil {
			return fmt.Errorf("set project stage: %w", err)
		}
		if err := e.writeEventTx(ctx, q, p.ID, nil, domain.EventGoalPassed, map[string]any{
			"goals": len(rows),
		}); err != nil {
			return err
		}
		return e.queue.EnqueueStage(ctx, tx, 4, p.ID)
	})
}

// implementGoal drives one goal through the worker/test loop. It returns the
// goal in its final state for this run.
func (e *Engine) implementGoal(ctx context.Context, p domain.Project, g domain.Goal) (domain.Goal, error) {
	if g.WorktreePath == "" {
		var err error
		g, err = e.ensureWorktree(ctx, p, g)
		if err != nil {
			return g, e.failProject(ctx, p.ID, "worktree setup failed: "+err.Error())
		}
	}
	if g.Status == domain.GoalReady {
		ok, err := e.transitionGoal(ctx, g.ID, domain.GoalReady, domain.GoalInProgress)
		if err != nil {
			return g, err
		}
		if !ok {
			return g, nil
		}
		g.Status = domain.GoalInProgress
		if err := e.writeEvent(ctx, p.ID, &g.ID, domain.EventGoalStarted, map[string]any{
			"title": g.Title,
		}); err != nil {
			return g, err
		}
	}

	testRows, err := e.store.Queries.ListTestCases(ctx, g.ID)
	if err != nil {
		return g, fmt.Errorf("list test cases: %w", err)
	}
	if len(testRows) == 0 {
		return g, e.goalBlocked(ctx, p, g, "no baseline tests recorded for goal")
	}
	specs := make([]agents.TestSpec, 0, len(testRows))
	for _, row := range testRows {
		content, err := readRepoFile(g.WorktreePath, row.FilePath)
		if err != nil {
			return g, e.goalBlocked(ctx, p, g, "baseline test file missing: "+row.FilePath)
		}
		specs = append(specs, agents.TestSpec{
			Name:                row.Name,
			FilePath:            row.FilePath,
			AcceptanceCriterion: row.AcceptanceCriterion,
			Content:             content,
		})
	}

	maxAttempts := p.MaxAttemptsPerGoal + g.ExtraAttempts
	feedback := ""
	previousFailure := ""
	for {
		if err := ctx.Err(); err != nil {
			return g, err
		}
		files, summary, usage, err := e.worker.Implement(ctx, agents.ImplementInput{
			Project:  p,
			Goal:     g,
			Tests:    specs,
			Feedback: feedback,
		})
		if err := e.addUsage(ctx, p, usage.CostMicros); err != nil {
			return g, err
		}
		if err != nil {
			return g, e.goalBlocked(ctx, p, g, "worker failed: "+err.Error())
		}
		if path := sensitiveChanges(files); path != "" {
			return g, e.goalBlocked(ctx, p, g, "worker modified a protected path: "+path)
		}
		if err := writeFiles(g.WorktreePath, files); err != nil {
			return g, e.failProject(ctx, p.ID, "write worker output failed: "+err.Error())
		}
		if err := e.git.CommitAll(ctx, g.WorktreePath, "feat: "+g.Title); err != nil {
			return g, e.failProject(ctx, p.ID, "commit failed: "+err.Error())
		}
		if g.Status == domain.GoalInProgress {
			ok, err := e.transitionGoal(ctx, g.ID, domain.GoalInProgress, domain.GoalTesting)
			if err != nil {
				return g, err
			}
			if !ok {
				return g, nil
			}
			g.Status = domain.GoalTesting
		}

		res, err := e.runSandbox(ctx, g.WorktreePath, []string{"sh", "-lc", "go test ./..."})
		if err != nil {
			return g, e.failProject(ctx, p.ID, "sandbox failed: "+err.Error())
		}
		if err := e.recordTestRun(ctx, g.ID, res, nil); err != nil {
			return g, err
		}
		if res.Passed() {
			ok, err := e.transitionGoal(ctx, g.ID, domain.GoalTesting, domain.GoalPassed)
			if err != nil {
				return g, err
			}
			if !ok {
				return g, nil
			}
			g.Status = domain.GoalPassed
			if err := e.writeEvent(ctx, p.ID, &g.ID, domain.EventGoalPassed, map[string]any{
				"title":   g.Title,
				"summary": summary,
			}); err != nil {
				return g, err
			}
			return g, nil
		}

		attempts, err := e.store.Queries.IncrementGoalAttempts(ctx, g.ID)
		if err != nil {
			return g, fmt.Errorf("increment attempts: %w", err)
		}
		g.Attempts = int(attempts)
		feedback = truncate(res.Output, 8<<10)
		reason := "tests still failing"
		if res.TimedOut {
			reason = "test run timed out"
		}
		reasonCopy := feedback
		if reasonCopy == "" {
			reasonCopy = reason
		}
		if err := e.store.Queries.SetGoalLastError(ctx, sqlc.SetGoalLastErrorParams{ID: g.ID, LastError: &reasonCopy}); err != nil {
			return g, fmt.Errorf("store goal error: %w", err)
		}
		fingerprint := truncate(res.Output, 500)
		if int(attempts) >= maxAttempts {
			return g, e.goalBlocked(ctx, p, g, fmt.Sprintf("attempt limit reached (%d): %s", attempts, reason))
		}
		if fingerprint != "" && fingerprint == previousFailure {
			return g, e.goalBlocked(ctx, p, g, "the same test failure repeated twice")
		}
		previousFailure = fingerprint

		ok, err := e.transitionGoal(ctx, g.ID, domain.GoalTesting, domain.GoalInProgress)
		if err != nil {
			return g, err
		}
		if !ok {
			return g, nil
		}
		g.Status = domain.GoalInProgress
	}
}
