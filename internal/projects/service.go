// Package projects is the application service for project lifecycle and reads.
package projects

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

var (
	ErrNotFound            = errors.New("project not found")
	ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")
	ErrInvalidLimits       = errors.New("invalid limits")
	ErrInvalidRepo         = errors.New("invalid repository url")
	ErrInvalidInput        = errors.New("invalid project input")
	ErrInvalidLimit        = errors.New("invalid page limit")
	ErrInvalidCursor       = errors.New("invalid cursor")
	ErrInvalidState        = errors.New("project is not in a state that allows this operation")
)

type EventWriter interface {
	Write(ctx context.Context, q *sqlc.Queries, e domain.Event) error
}

type Enqueuer interface {
	EnqueueStage(ctx context.Context, tx pgx.Tx, stage int, projectID uuid.UUID) error
}

type Options struct {
	Defaults domain.Limits
	Max      domain.Limits
}

type Service struct {
	store    *store.Store
	events   EventWriter
	queue    Enqueuer
	defaults domain.Limits
	max      domain.Limits
}

type CreateInput struct {
	Name        string
	Description string
	Prompt      string
	Autonomy    domain.AutonomyLevel
	RepoURL     string
	Limits      *domain.Limits
}

func New(st *store.Store, events EventWriter, queue Enqueuer, opts Options) *Service {
	return &Service{
		store:    st,
		events:   events,
		queue:    queue,
		defaults: opts.Defaults,
		max:      opts.Max,
	}
}

func (s *Service) Create(ctx context.Context, ownerID, idempotencyKey string, in CreateInput) (domain.Project, error) {
	if ownerID == "" || idempotencyKey == "" {
		return domain.Project{}, ErrInvalidInput
	}
	if !validAutonomy(in.Autonomy) {
		return domain.Project{}, ErrInvalidInput
	}
	if err := validateRepoURL(in.RepoURL); err != nil {
		return domain.Project{}, err
	}
	limits, err := s.resolveLimits(in.Limits)
	if err != nil {
		return domain.Project{}, err
	}
	hash, err := requestHash(in, limits)
	if err != nil {
		return domain.Project{}, err
	}

	var result domain.Project
	err = s.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		row, err := q.CreateProject(ctx, sqlc.CreateProjectParams{
			OwnerID:            ownerID,
			Name:               in.Name,
			Description:        in.Description,
			Prompt:             in.Prompt,
			AutonomyLevel:      string(in.Autonomy),
			MaxTimeSeconds:     limits.MaxTimeSeconds,
			MaxCostMicros:      limits.MaxCostMicros,
			MaxAttemptsPerGoal: int64(limits.MaxAttemptsPerGoal),
			IdempotencyKey:     idempotencyKey,
			RequestHash:        hash,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			existing, getErr := q.GetProjectByIdempotencyKey(ctx, sqlc.GetProjectByIdempotencyKeyParams{
				OwnerID:        ownerID,
				IdempotencyKey: idempotencyKey,
			})
			if getErr != nil {
				return fmt.Errorf("load idempotent project: %w", getErr)
			}
			if existing.RequestHash != hash {
				return ErrIdempotencyConflict
			}
			result = store.ProjectFromRow(existing)
			return nil
		}
		if err != nil {
			return fmt.Errorf("create project: %w", err)
		}

		if in.RepoURL != "" {
			if _, err := q.CreateRepository(ctx, sqlc.CreateRepositoryParams{
				ProjectID:     row.ID,
				Provider:      repoProvider(in.RepoURL),
				Url:           in.RepoURL,
				DefaultBranch: "main",
			}); err != nil {
				return fmt.Errorf("create repository: %w", err)
			}
		}

		if err := s.writeEvent(ctx, q, row.ID, nil, domain.EventProjectCreated, map[string]any{
			"name":     in.Name,
			"autonomy": in.Autonomy,
			"repo_url": in.RepoURL,
		}); err != nil {
			return err
		}
		if err := s.queue.EnqueueStage(ctx, tx, 1, row.ID); err != nil {
			return fmt.Errorf("enqueue stage1: %w", err)
		}

		result = store.ProjectFromRow(row)
		return nil
	})
	return result, err
}

func (s *Service) Get(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error) {
	row, err := s.store.Queries.GetProject(ctx, sqlc.GetProjectParams{ID: id, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Project{}, ErrNotFound
	}
	if err != nil {
		return domain.Project{}, fmt.Errorf("get project: %w", err)
	}
	return store.ProjectFromRow(row), nil
}

func (s *Service) List(ctx context.Context, ownerID, cursor string, limit int) ([]domain.Project, string, error) {
	if limit <= 0 || limit > 100 {
		return nil, "", ErrInvalidLimit
	}
	fetch := int32(limit + 1)
	var rows []sqlc.Project
	var err error
	if cursor == "" {
		rows, err = s.store.Queries.ListProjects(ctx, sqlc.ListProjectsParams{
			OwnerID: ownerID,
			Limit:   fetch,
		})
	} else {
		createdAt, id, decErr := decodeCursor(cursor)
		if decErr != nil {
			return nil, "", ErrInvalidCursor
		}
		rows, err = s.store.Queries.ListProjectsAfter(ctx, sqlc.ListProjectsAfterParams{
			OwnerID:         ownerID,
			CursorCreatedAt: createdAt,
			CursorID:        id,
			PageLimit:       fetch,
		})
	}
	if err != nil {
		return nil, "", fmt.Errorf("list projects: %w", err)
	}

	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	out := make([]domain.Project, len(rows))
	for i, row := range rows {
		out[i] = store.ProjectFromRow(row)
	}
	return out, next, nil
}

func (s *Service) Pause(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error) {
	var result domain.Project
	err := s.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		rows, err := q.PauseProject(ctx, sqlc.PauseProjectParams{ID: id, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("pause project: %w", err)
		}
		if rows == 0 {
			return s.stateError(ctx, q, ownerID, id)
		}
		row, err := q.GetProject(ctx, sqlc.GetProjectParams{ID: id, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("load paused project: %w", err)
		}
		if err := s.writeEvent(ctx, q, id, nil, domain.EventProjectPaused, nil); err != nil {
			return err
		}
		result = store.ProjectFromRow(row)
		return nil
	})
	return result, err
}

func (s *Service) Resume(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error) {
	var result domain.Project
	err := s.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		rows, err := q.ResumeProject(ctx, sqlc.ResumeProjectParams{ID: id, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("resume project: %w", err)
		}
		if rows == 0 {
			return s.stateError(ctx, q, ownerID, id)
		}
		row, err := q.GetProject(ctx, sqlc.GetProjectParams{ID: id, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("load resumed project: %w", err)
		}
		if err := s.writeEvent(ctx, q, id, nil, domain.EventProjectResumed, nil); err != nil {
			return err
		}
		if err := s.queue.EnqueueStage(ctx, tx, int(row.Stage), id); err != nil {
			return fmt.Errorf("enqueue resumed stage: %w", err)
		}
		result = store.ProjectFromRow(row)
		return nil
	})
	return result, err
}

func (s *Service) Cancel(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error) {
	var result domain.Project
	err := s.store.WithTx(ctx, func(tx pgx.Tx, q *sqlc.Queries) error {
		rows, err := q.CancelProject(ctx, sqlc.CancelProjectParams{ID: id, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("cancel project: %w", err)
		}
		if rows == 0 {
			return s.stateError(ctx, q, ownerID, id)
		}
		if err := q.CancelOpenHumanTasks(ctx, id); err != nil {
			return fmt.Errorf("cancel human tasks: %w", err)
		}
		row, err := q.GetProject(ctx, sqlc.GetProjectParams{ID: id, OwnerID: ownerID})
		if err != nil {
			return fmt.Errorf("load cancelled project: %w", err)
		}
		if err := s.writeEvent(ctx, q, id, nil, domain.EventProjectCancelled, nil); err != nil {
			return err
		}
		result = store.ProjectFromRow(row)
		return nil
	})
	return result, err
}

func (s *Service) ListEvents(ctx context.Context, ownerID string, id uuid.UUID, afterID int64, limit int) ([]domain.EventRecord, error) {
	if limit <= 0 || limit > 500 {
		return nil, ErrInvalidLimit
	}
	if _, err := s.Get(ctx, ownerID, id); err != nil {
		return nil, err
	}
	rows, err := s.store.Queries.ListEvents(ctx, sqlc.ListEventsParams{
		ProjectID: id,
		OwnerID:   ownerID,
		ID:        afterID,
		Limit:     int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	out := make([]domain.EventRecord, len(rows))
	for i, row := range rows {
		out[i] = store.EventFromRow(row)
	}
	return out, nil
}

func (s *Service) stateError(ctx context.Context, q *sqlc.Queries, ownerID string, id uuid.UUID) error {
	_, err := q.GetProject(ctx, sqlc.GetProjectParams{ID: id, OwnerID: ownerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("load project: %w", err)
	}
	return ErrInvalidState
}

func (s *Service) writeEvent(ctx context.Context, q *sqlc.Queries, projectID uuid.UUID, goalID *uuid.UUID, typ string, payload map[string]any) error {
	raw := []byte("{}")
	if payload != nil {
		var err error
		raw, err = json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal event payload: %w", err)
		}
	}
	return s.events.Write(ctx, q, domain.Event{
		ProjectID: projectID,
		GoalID:    goalID,
		ActorType: domain.ActorSystem,
		ActorID:   "orchestrator",
		Type:      typ,
		Payload:   raw,
	})
}

func (s *Service) resolveLimits(req *domain.Limits) (domain.Limits, error) {
	l := s.defaults
	if req != nil {
		if req.MaxTimeSeconds != 0 {
			l.MaxTimeSeconds = req.MaxTimeSeconds
		}
		if req.MaxCostMicros != 0 {
			l.MaxCostMicros = req.MaxCostMicros
		}
		if req.MaxAttemptsPerGoal != 0 {
			l.MaxAttemptsPerGoal = req.MaxAttemptsPerGoal
		}
	}
	if l.MaxTimeSeconds <= 0 || l.MaxCostMicros <= 0 || l.MaxAttemptsPerGoal <= 0 {
		return domain.Limits{}, ErrInvalidLimits
	}
	if l.MaxTimeSeconds > s.max.MaxTimeSeconds ||
		l.MaxCostMicros > s.max.MaxCostMicros ||
		l.MaxAttemptsPerGoal > s.max.MaxAttemptsPerGoal {
		return domain.Limits{}, ErrInvalidLimits
	}
	return l, nil
}

func requestHash(in CreateInput, limits domain.Limits) (string, error) {
	b, err := json.Marshal(struct {
		Name        string
		Description string
		Prompt      string
		Autonomy    domain.AutonomyLevel
		RepoURL     string
		Limits      domain.Limits
	}{
		Name:        in.Name,
		Description: in.Description,
		Prompt:      in.Prompt,
		Autonomy:    in.Autonomy,
		RepoURL:     in.RepoURL,
		Limits:      limits,
	})
	if err != nil {
		return "", fmt.Errorf("hash request: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func validAutonomy(a domain.AutonomyLevel) bool {
	return a == domain.AutonomyFull || a == domain.AutonomyGated || a == domain.AutonomyStep
}

func validateRepoURL(raw string) error {
	if raw == "" {
		return nil
	}
	if len(raw) > 500 || strings.ContainsAny(raw, "\x00\r\n") {
		return ErrInvalidRepo
	}
	if strings.HasPrefix(raw, "git@") && strings.Contains(raw, ":") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ErrInvalidRepo
	}
	switch u.Scheme {
	case "https", "ssh", "git":
	default:
		return ErrInvalidRepo
	}
	if u.User != nil {
		if _, hasPassword := u.User.Password(); hasPassword {
			return ErrInvalidRepo
		}
	}
	return nil
}

func repoProvider(raw string) string {
	if strings.Contains(strings.ToLower(raw), "github.com") {
		return "github"
	}
	return "local"
}
