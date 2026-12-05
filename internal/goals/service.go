// Package goals is the application service for reading and editing goals.
package goals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/events"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

var (
	ErrNotFound     = errors.New("goal not found")
	ErrInvalidState = errors.New("goal is not in a state that allows this operation")
	ErrInvalidInput = errors.New("invalid goal input")
)

type Enqueuer interface {
	EnqueueStage(ctx context.Context, tx pgx.Tx, stage int, projectID uuid.UUID) error
}

type Service struct {
	store  *store.Store
	events events.Writer
	queue  Enqueuer
}

func New(st *store.Store, queue Enqueuer) *Service {
	return &Service{store: st, events: events.Writer{}, queue: queue}
}

type PatchInput struct {
	Title              *string
	Prompt             *string
	AcceptanceCriteria *[]string
	ExpectedFiles      *[]string
}

type Details struct {
	Goal  domain.Goal
	Tests []domain.TestCase
	Runs  []domain.TestRun
}

func (s *Service) List(ctx context.Context, ownerID string, projectID uuid.UUID) ([]domain.Goal, error) {
	if _, err := s.store.Queries.GetProject(ctx, sqlc.GetProjectParams{ID: projectID, OwnerID: ownerID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load project: %w", err)
	}
	rows, err := s.store.Queries.ListGoals(ctx, sqlc.ListGoalsParams{ProjectID: projectID, OwnerID: ownerID})
	if err != nil {
		return nil, fmt.Errorf("list goals: %w", err)
	}
	out := make([]domain.Goal, len(rows))
	for i, row := range rows {
		out[i] = store.GoalFromRow(row)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, ownerID string, id uuid.UUID, includeTests, includeRuns bool) (Details, error) {
	row, err := s.store.Queries.GetGoal(ctx, sqlc.GetGoalParams{ID: id, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Details{}, ErrNotFound
	}
	if err != nil {
		return Details{}, fmt.Errorf("get goal: %w", err)
	}
	out := Details{Goal: store.GoalFromRow(row)}
	if includeTests || includeRuns {
		tests, err := s.store.Queries.ListTestCases(ctx, id)
		if err != nil {
			return Details{}, fmt.Errorf("list test cases: %w", err)
		}
		for _, t := range tests {
			out.Tests = append(out.Tests, store.TestCaseFromRow(t))
		}
	}
	if includeRuns {
		runs, err := s.store.Queries.ListTestRuns(ctx, sqlc.ListTestRunsParams{GoalID: id, Limit: 100})
		if err != nil {
			return Details{}, fmt.Errorf("list test runs: %w", err)
		}
		for _, r := range runs {
			out.Runs = append(out.Runs, store.TestRunFromRow(r))
		}
	}
	return out, nil
}

func (s *Service) Patch(ctx context.Context, ownerID string, id uuid.UUID, in PatchInput) (domain.Goal, error) {
	var result domain.Goal
	err := s.store.WithTx(ctx, func(_ pgx.Tx, q *sqlc.Queries) error {
		row, err := q.GetGoal(ctx, sqlc.GetGoalParams{ID: id, OwnerID: ownerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get goal: %w", err)
		}
		goal := store.GoalFromRow(row)
		project, err := q.GetProjectForUpdate(ctx, sqlc.GetProjectForUpdateParams{ID: goal.ProjectID, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("lock project: %w", err)
		}
		if goal.Status != domain.GoalBlocked && domain.ProjectStatus(project.Status) != domain.ProjectAwaitingHuman {
			return ErrInvalidState
		}

		if in.Title != nil {
			title := *in.Title
			if len(title) < 3 || len(title) > 200 {
				return ErrInvalidInput
			}
			goal.Title = title
		}
		if in.Prompt != nil {
			prompt := *in.Prompt
			if len(prompt) < 3 || len(prompt) > 8000 {
				return ErrInvalidInput
			}
			goal.Prompt = prompt
		}
		if in.AcceptanceCriteria != nil {
			criteria := *in.AcceptanceCriteria
			if len(criteria) == 0 || len(criteria) > 20 {
				return ErrInvalidInput
			}
			for _, c := range criteria {
				if len(c) == 0 || len(c) > 500 {
					return ErrInvalidInput
				}
			}
			goal.AcceptanceCriteria = criteria
		}
		if in.ExpectedFiles != nil {
			for _, f := range *in.ExpectedFiles {
				if err := domain.SafeRelPath(f); err != nil {
					return ErrInvalidInput
				}
			}
			goal.ExpectedFiles = *in.ExpectedFiles
		}
		criteria, err := json.Marshal(goal.AcceptanceCriteria)
		if err != nil {
			return fmt.Errorf("marshal acceptance criteria: %w", err)
		}
		if err := q.UpdateGoalPlan(ctx, sqlc.UpdateGoalPlanParams{
			ID:                 id,
			Title:              goal.Title,
			Prompt:             goal.Prompt,
			AcceptanceCriteria: criteria,
			ExpectedFiles:      goal.ExpectedFiles,
		}); err != nil {
			return fmt.Errorf("update goal: %w", err)
		}
		result = goal
		return nil
	})
	return result, err
}

func (s *Service) Retry(ctx context.Context, ownerID string, id uuid.UUID, guidance string, extraAttempts int) (domain.Goal, error) {
	if extraAttempts < 0 || extraAttempts > 10 {
		return domain.Goal{}, ErrInvalidInput
	}
	if len(guidance) > 4000 {
		return domain.Goal{}, ErrInvalidInput
	}
	var result domain.Goal
	err := s.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		row, err := q.GetGoal(ctx, sqlc.GetGoalParams{ID: id, OwnerID: ownerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get goal: %w", err)
		}
		goal := store.GoalFromRow(row)
		if goal.Status != domain.GoalBlocked {
			return ErrInvalidState
		}
		project, err := q.GetProjectForUpdate(ctx, sqlc.GetProjectForUpdateParams{ID: goal.ProjectID, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("lock project: %w", err)
		}
		rows, err := q.ResetGoalForRetry(ctx, id)
		if err != nil {
			return fmt.Errorf("reset goal: %w", err)
		}
		if rows == 0 {
			return ErrInvalidState
		}
		if extraAttempts > 0 {
			if err := q.AddGoalExtraAttempts(ctx, sqlc.AddGoalExtraAttemptsParams{ID: id, ExtraAttempts: int32(extraAttempts)}); err != nil { //nolint:gosec // bounded to 0..10 above
				return fmt.Errorf("add extra attempts: %w", err)
			}
		}
		if guidance != "" {
			if err := q.SetGoalGuidance(ctx, sqlc.SetGoalGuidanceParams{ID: id, Guidance: guidance}); err != nil {
				return fmt.Errorf("store guidance: %w", err)
			}
		}
		if err := q.ResolveOpenTasksForGoal(ctx, sqlc.ResolveOpenTasksForGoalParams{
			ProjectID:  goal.ProjectID,
			GoalID:     &id,
			ResolvedBy: &ownerID,
			Decision:   ptr("retry"),
		}); err != nil {
			return fmt.Errorf("resolve open task: %w", err)
		}

		status := domain.ProjectStatus(project.Status)
		if status == domain.ProjectAwaitingHuman {
			rows, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
				ID:         project.ID,
				FromStatus: string(status),
				ToStatus:   string(domain.ProjectOngoing),
			})
			if err != nil {
				return fmt.Errorf("resume project: %w", err)
			}
			if rows > 0 {
				if err := s.queue.EnqueueStage(ctx, tx, int(project.Stage), project.ID); err != nil {
					return fmt.Errorf("enqueue stage: %w", err)
				}
			}
		}
		if err := s.events.Write(ctx, q, domain.Event{
			ProjectID: goal.ProjectID,
			GoalID:    &id,
			ActorType: domain.ActorHuman,
			ActorID:   ownerID,
			Type:      domain.EventGoalRetried,
			Payload:   []byte(`{"extra_attempts":` + fmt.Sprint(extraAttempts) + `}`),
		}); err != nil {
			return err
		}
		goal.Status = domain.GoalReady
		goal.ExtraAttempts += extraAttempts
		goal.Guidance = guidance
		result = goal
		return nil
	})
	return result, err
}

func ptr(s string) *string { return &s }
