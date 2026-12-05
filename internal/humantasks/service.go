// Package humantasks resolves approval and escalation tasks atomically.
package humantasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/events"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

var (
	ErrNotFound       = errors.New("human task not found")
	ErrAlreadyHandled = errors.New("human task is not open")
	ErrInvalidInput   = errors.New("invalid human task input")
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

func (s *Service) List(ctx context.Context, ownerID, status string, limit int) ([]domain.HumanTask, error) {
	if status != "" && status != string(domain.TaskOpen) && status != string(domain.TaskResolved) &&
		status != string(domain.TaskExpired) && status != string(domain.TaskCancelled) {
		return nil, ErrInvalidInput
	}
	if limit <= 0 || limit > 100 {
		return nil, ErrInvalidInput
	}
	rows, err := s.store.Queries.ListHumanTasks(ctx, sqlc.ListHumanTasksParams{
		OwnerID: ownerID,
		Column2: status,
		Limit:   int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list human tasks: %w", err)
	}
	out := make([]domain.HumanTask, len(rows))
	for i, row := range rows {
		out[i] = store.HumanTaskFromRow(row)
	}
	return out, nil
}

func (s *Service) Resolve(ctx context.Context, ownerID string, id uuid.UUID, decision, note string) (domain.HumanTask, error) {
	decision = strings.TrimSpace(decision)
	if decision == "" || len(decision) > 40 || len(note) > 4000 {
		return domain.HumanTask{}, ErrInvalidInput
	}
	var result domain.HumanTask
	err := s.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		row, err := q.GetHumanTaskForUpdateOwned(ctx, sqlc.GetHumanTaskForUpdateOwnedParams{ID: id, OwnerID: ownerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("load human task: %w", err)
		}
		task := store.HumanTaskFromRow(row)
		if task.Status != domain.TaskOpen {
			return ErrAlreadyHandled
		}
		if !validDecision(task.Options, decision) {
			return ErrInvalidInput
		}
		rows, err := q.ResolveHumanTask(ctx, sqlc.ResolveHumanTaskParams{
			ID:         id,
			ResolvedBy: &ownerID,
			Decision:   &decision,
		})
		if err != nil {
			return fmt.Errorf("resolve human task: %w", err)
		}
		if rows == 0 {
			return ErrAlreadyHandled
		}

		projectRow, err := q.GetProjectForUpdate(ctx, sqlc.GetProjectForUpdateParams{ID: task.ProjectID, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("lock project: %w", err)
		}
		p := store.ProjectFromRow(projectRow)
		if err := s.apply(ctx, tx, q, p, task, decision, note); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{
			"task_id":  task.ID,
			"kind":     task.Kind,
			"decision": decision,
			"note":     note,
		})
		if err := s.events.Write(ctx, q, domain.Event{
			ProjectID: task.ProjectID,
			GoalID:    task.GoalID,
			ActorType: domain.ActorHuman,
			ActorID:   ownerID,
			Type:      domain.EventHumanTaskResolved,
			Payload:   payload,
		}); err != nil {
			return err
		}
		task.Status = domain.TaskResolved
		task.Decision = &decision
		task.ResolvedBy = &ownerID
		result = task
		return nil
	})
	return result, err
}

func (s *Service) apply(ctx context.Context, tx pgx.Tx, q *sqlc.Queries, p domain.Project, task domain.HumanTask, decision, note string) error {
	switch task.Kind {
	case domain.TaskPlanApproval:
		switch decision {
		case "approve":
			return s.resume(ctx, tx, q, p, 2)
		case "reject":
			return s.cancel(ctx, q, p, "plan rejected")
		}
	case domain.TaskTestReview:
		switch decision {
		case "approve":
			return s.resume(ctx, tx, q, p, 3)
		case "request_changes":
			if err := q.DeleteTestCasesForProject(ctx, p.ID); err != nil {
				return fmt.Errorf("delete test cases: %w", err)
			}
			if err := q.ResetGoalsForTests(ctx, p.ID); err != nil {
				return fmt.Errorf("reset goals for tests: %w", err)
			}
			return s.resume(ctx, tx, q, p, 2)
		case "reject":
			return s.cancel(ctx, q, p, "tests rejected")
		}
	case domain.TaskGoalApproval:
		switch decision {
		case "approve":
			return s.resume(ctx, tx, q, p, 3)
		case "reject":
			return s.cancel(ctx, q, p, "goal rejected by reviewer")
		}
	case domain.TaskBlockedGoal:
		if task.GoalID == nil {
			return ErrInvalidInput
		}
		switch decision {
		case "retry":
			rows, err := q.ResetGoalForRetry(ctx, *task.GoalID)
			if err != nil {
				return fmt.Errorf("reset goal: %w", err)
			}
			if rows == 0 {
				return ErrAlreadyHandled
			}
			// A goal can block while tests are still being written (stage 2)
			// or during implementation (stage 3); resume where it stopped.
			stage := int(p.Stage)
			if stage != 2 && stage != 3 {
				stage = 3
			}
			return s.resume(ctx, tx, q, p, stage)
		case "skip":
			if _, err := q.MarkGoalFailed(ctx, *task.GoalID); err != nil {
				return fmt.Errorf("skip goal: %w", err)
			}
			stage := int(p.Stage)
			if stage != 2 && stage != 3 {
				stage = 3
			}
			return s.resume(ctx, tx, q, p, stage)
		case "cancel":
			return s.cancel(ctx, q, p, "blocked goal cancelled")
		}
	case domain.TaskMergeConflict:
		switch decision {
		case "retry":
			return s.resume(ctx, tx, q, p, 4)
		case "skip":
			if task.GoalID != nil {
				if _, err := q.MarkGoalFailed(ctx, *task.GoalID); err != nil {
					return fmt.Errorf("skip goal: %w", err)
				}
			}
			return s.resume(ctx, tx, q, p, 4)
		case "cancel":
			return s.cancel(ctx, q, p, "merge conflict cancelled")
		}
	case domain.TaskFinalReview:
		switch decision {
		case "approve":
			return s.resume(ctx, tx, q, p, 5)
		case "request_changes":
			return s.resume(ctx, tx, q, p, 4)
		case "reject":
			return s.cancel(ctx, q, p, "final review rejected")
		}
	}
	return ErrInvalidInput
}

func (s *Service) resume(ctx context.Context, tx pgx.Tx, q *sqlc.Queries, p domain.Project, stage int) error {
	if stage < 0 || stage > math.MaxInt16 {
		return ErrInvalidInput
	}
	if p.Status == domain.ProjectAwaitingHuman {
		rows, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
			ID:         p.ID,
			FromStatus: string(domain.ProjectAwaitingHuman),
			ToStatus:   string(domain.ProjectOngoing),
		})
		if err != nil {
			return fmt.Errorf("resume project: %w", err)
		}
		if rows == 0 {
			return nil
		}
	}
	if err := q.SetProjectStage(ctx, sqlc.SetProjectStageParams{ID: p.ID, Stage: int16(stage)}); err != nil { //nolint:gosec // bounded above
		return fmt.Errorf("set project stage: %w", err)
	}
	return s.queue.EnqueueStage(ctx, tx, stage, p.ID)
}

func (s *Service) cancel(ctx context.Context, q *sqlc.Queries, p domain.Project, reason string) error {
	rows, err := q.CancelProjectSystem(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("cancel project: %w", err)
	}
	if rows == 0 {
		return nil
	}
	if err := q.CancelOpenHumanTasks(ctx, p.ID); err != nil {
		return fmt.Errorf("cancel open tasks: %w", err)
	}
	payload, _ := json.Marshal(map[string]any{"reason": reason})
	return s.events.Write(ctx, q, domain.Event{
		ProjectID: p.ID,
		ActorType: domain.ActorHuman,
		ActorID:   "human",
		Type:      domain.EventProjectCancelled,
		Payload:   payload,
	})
}

func validDecision(options []string, decision string) bool {
	for _, o := range options {
		if o == decision {
			return true
		}
	}
	return false
}
