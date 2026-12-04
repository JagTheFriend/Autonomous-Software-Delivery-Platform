// Package projects is the application service for project creation and reads.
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
)

type EventWriter interface {
	Write(ctx context.Context, q *sqlc.Queries, e domain.Event) error
}

type Enqueuer interface {
	EnqueueStage1(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) error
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
			result = toDomainProject(existing)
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

		payload, err := json.Marshal(map[string]any{
			"name":     in.Name,
			"autonomy": in.Autonomy,
			"repo_url": in.RepoURL,
		})
		if err != nil {
			return fmt.Errorf("marshal event payload: %w", err)
		}
		if err := s.events.Write(ctx, q, domain.Event{
			ProjectID: row.ID,
			ActorType: domain.ActorSystem,
			ActorID:   "orchestrator",
			Type:      "project.created",
			Payload:   payload,
		}); err != nil {
			return err
		}
		if err := s.queue.EnqueueStage1(ctx, tx, row.ID); err != nil {
			return fmt.Errorf("enqueue stage1: %w", err)
		}

		result = toDomainProject(row)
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
	return toDomainProject(row), nil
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
		out[i] = toDomainProject(row)
	}
	return out, next, nil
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
