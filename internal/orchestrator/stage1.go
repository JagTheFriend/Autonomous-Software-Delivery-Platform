package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

func (e *Engine) runStage1(ctx context.Context, p domain.Project) error {
	if p.Status == domain.ProjectAwaitingHuman {
		return nil
	}
	goals, err := e.store.Queries.ListGoalsForProject(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("list goals: %w", err)
	}
	if len(goals) > 0 {
		return e.finishPlanning(ctx, p)
	}

	if p.Status == domain.ProjectStarting {
		ok, err := e.transitionProject(ctx, p.ID, domain.ProjectStarting, domain.ProjectPlanning)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		p.Status = domain.ProjectPlanning
	}
	if p.Status != domain.ProjectPlanning {
		return nil
	}

	specs, err := e.makePlan(ctx, p)
	if errors.Is(err, errStop) {
		return errStop
	}
	if err != nil {
		return e.failProject(ctx, p.ID, err.Error())
	}

	repo, err := e.ensureRepo(ctx, p)
	if err != nil {
		return e.failProject(ctx, p.ID, "repository setup failed: "+err.Error())
	}

	ids := make([]uuid.UUID, len(specs))
	for i := range ids {
		ids[i] = uuid.New()
	}

	err = e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		for i, spec := range specs {
			depends := make([]uuid.UUID, 0, len(spec.DependsOn))
			for _, d := range spec.DependsOn {
				depends = append(depends, ids[d])
			}
			criteria, err := json.Marshal(spec.AcceptanceCriteria)
			if err != nil {
				return fmt.Errorf("marshal acceptance criteria: %w", err)
			}
			if _, err := q.CreateGoal(ctx, sqlc.CreateGoalParams{
				ID:                 ids[i],
				ProjectID:          p.ID,
				Title:              spec.Title,
				Prompt:             spec.Prompt,
				AcceptanceCriteria: criteria,
				DependsOn:          depends,
				ExpectedFiles:      spec.ExpectedFiles,
				Status:             string(domain.GoalPending),
				Position:           int32(i),
			}); err != nil {
				return fmt.Errorf("create goal: %w", err)
			}
		}
		if repo.URL != "" {
			if err := e.saveRepoTx(ctx, q, p.ID, repo); err != nil {
				return err
			}
		}
		if err := q.SetProjectStage(ctx, sqlc.SetProjectStageParams{ID: p.ID, Stage: 2}); err != nil {
			return fmt.Errorf("set project stage: %w", err)
		}
		if err := e.writeEventTx(ctx, q, p.ID, nil, domain.EventProjectPlanned, map[string]any{
			"goals": len(specs),
		}); err != nil {
			return err
		}
		if e.requireGate(p.Autonomy) {
			rows, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
				ID:         p.ID,
				FromStatus: string(domain.ProjectPlanning),
				ToStatus:   string(domain.ProjectAwaitingHuman),
			})
			if err != nil {
				return fmt.Errorf("pause for plan approval: %w", err)
			}
			if rows == 0 {
				return nil
			}
			_, err = e.createTask(ctx, q, p, domain.TaskPlanApproval, nil, map[string]any{
				"project": p.Name,
				"goals":   len(specs),
			}, []string{"approve", "reject"}, "cancel")
			return err
		}
		return e.queue.EnqueueStage(ctx, tx, 2, p.ID)
	})
	if err != nil {
		return err
	}
	e.log.Info("project planned", "project_id", p.ID, "goals", len(specs))
	return nil
}

func (e *Engine) finishPlanning(ctx context.Context, p domain.Project) error {
	if p.Status == domain.ProjectStarting {
		ok, err := e.transitionProject(ctx, p.ID, domain.ProjectStarting, domain.ProjectPlanning)
		if err != nil || !ok {
			return err
		}
		p.Status = domain.ProjectPlanning
	}
	if p.Status == domain.ProjectAwaitingHuman {
		return nil
	}
	err := e.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		if err := q.SetProjectStage(ctx, sqlc.SetProjectStageParams{ID: p.ID, Stage: 2}); err != nil {
			return fmt.Errorf("set project stage: %w", err)
		}
		if e.requireGate(p.Autonomy) {
			rows, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
				ID:         p.ID,
				FromStatus: string(p.Status),
				ToStatus:   string(domain.ProjectAwaitingHuman),
			})
			if err != nil {
				return fmt.Errorf("pause for plan approval: %w", err)
			}
			if rows == 0 {
				return nil
			}
			_, err = e.createTask(ctx, q, p, domain.TaskPlanApproval, nil, map[string]any{
				"project": p.Name,
			}, []string{"approve", "reject"}, "cancel")
			return err
		}
		return e.queue.EnqueueStage(ctx, tx, 2, p.ID)
	})
	if err != nil {
		return err
	}
	return errStop
}

func (e *Engine) makePlan(ctx context.Context, p domain.Project) ([]agents.GoalSpec, error) {
	var lastErr error
	for attempt := 0; attempt <= e.cfg.PlanRetries; attempt++ {
		plan, usage, err := e.planner.Plan(ctx, p)
		if err := e.addUsage(ctx, p, usage.CostMicros); err != nil {
			return nil, err
		}
		if err != nil {
			lastErr = err
			continue
		}
		goals, err := agents.CheckPlan(plan, e.cfg.MaxGoals)
		if err != nil {
			lastErr = err
			continue
		}
		return goals, nil
	}
	if lastErr == nil {
		lastErr = errors.New("planner returned no plan")
	}
	return nil, fmt.Errorf("planner failed after %d attempts: %w", e.cfg.PlanRetries+1, lastErr)
}

func (e *Engine) saveRepoTx(ctx context.Context, q *sqlc.Queries, projectID uuid.UUID, repo domain.Repository) error {
	_, err := q.UpsertRepository(ctx, sqlc.UpsertRepositoryParams{
		ProjectID:     projectID,
		Provider:      repo.Provider,
		Url:           repo.URL,
		DefaultBranch: repo.DefaultBranch,
	})
	if err != nil {
		return fmt.Errorf("save repository: %w", err)
	}
	return nil
}

var _ = store.RepositoryFromRow
