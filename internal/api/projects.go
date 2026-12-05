package api

import (
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/projects"
)

type createProjectRequest struct {
	Name        string         `json:"name" validate:"required,min=3,max=100"`
	Description string         `json:"description" validate:"required,min=10,max=1000"`
	Prompt      string         `json:"prompt" validate:"required,min=10,max=5000"`
	Autonomy    string         `json:"autonomy" validate:"required,oneof=full gated step"`
	Repo        *repoRequest   `json:"repo" validate:"omitempty"`
	Limits      *limitsRequest `json:"limits" validate:"omitempty"`
}

type repoRequest struct {
	URL string `json:"url" validate:"omitempty,max=500"`
}

type limitsRequest struct {
	MaxTimeSeconds     *int64 `json:"max_time_seconds" validate:"omitempty,gt=0"`
	MaxCostMicros      *int64 `json:"max_cost_micros" validate:"omitempty,gte=0"`
	MaxAttemptsPerGoal *int   `json:"max_attempts_per_goal" validate:"omitempty,gt=0"`
}

type projectResponse struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Status             string    `json:"status"`
	Stage              int       `json:"stage"`
	Autonomy           string    `json:"autonomy"`
	MaxTimeSeconds     int64     `json:"max_time_seconds"`
	MaxCostMicros      int64     `json:"max_cost_micros"`
	MaxAttemptsPerGoal int       `json:"max_attempts_per_goal"`
	CostMicros         int64     `json:"cost_micros"`
	TimeUsedSeconds    int64     `json:"time_used_seconds"`
	PRURL              *string   `json:"pr_url,omitempty"`
	ArtifactURL        *string   `json:"artifact_url,omitempty"`
	LastError          *string   `json:"last_error,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type dataResponse struct {
	Data any `json:"data"`
}

type listProjectsResponse struct {
	Data       []projectResponse `json:"data"`
	NextCursor string            `json:"next_cursor,omitempty"`
}

func (s *Server) createProject(c *echo.Context) error {
	if err := requireJSON(c); err != nil {
		return err
	}
	key := strings.TrimSpace(c.Request().Header.Get("Idempotency-Key"))
	if key == "" {
		return newError(http.StatusBadRequest, "missing_idempotency_key", "Idempotency-Key header is required")
	}
	if len(key) > 128 {
		return newError(http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key must be at most 128 characters")
	}

	var req createProjectRequest
	if err := c.Bind(&req); err != nil {
		return err
	}
	if err := c.Validate(&req); err != nil {
		return err
	}

	in := projects.CreateInput{
		Name:        req.Name,
		Description: req.Description,
		Prompt:      req.Prompt,
		Autonomy:    domain.AutonomyLevel(req.Autonomy),
	}
	if req.Repo != nil {
		in.RepoURL = req.Repo.URL
	}
	if req.Limits != nil {
		in.Limits = &domain.Limits{
			MaxTimeSeconds:     deref(req.Limits.MaxTimeSeconds),
			MaxCostMicros:      deref(req.Limits.MaxCostMicros),
			MaxAttemptsPerGoal: deref(req.Limits.MaxAttemptsPerGoal),
		}
	}

	p, err := s.projects.Create(c.Request().Context(), ownerID(c), key, in)
	if err != nil {
		return mapProjectError(err)
	}
	return c.JSON(http.StatusAccepted, dataResponse{Data: toProjectResponse(p, s.now())})
}

func (s *Server) getProject(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid project id")
	}
	p, err := s.projects.Get(c.Request().Context(), ownerID(c), id)
	if err != nil {
		return mapProjectError(err)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: toProjectResponse(p, s.now())})
}

func (s *Server) listProjects(c *echo.Context) error {
	limit := 20
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 100 {
			return newError(http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
		}
		limit = n
	}

	list, next, err := s.projects.List(c.Request().Context(), ownerID(c), c.QueryParam("cursor"), limit)
	if err != nil {
		return mapProjectError(err)
	}
	out := make([]projectResponse, len(list))
	now := s.now()
	for i, p := range list {
		out[i] = toProjectResponse(p, now)
	}
	return c.JSON(http.StatusOK, listProjectsResponse{Data: out, NextCursor: next})
}

func requireJSON(c *echo.Context) error {
	contentType := c.Request().Header.Get(echo.HeaderContentType)
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != echo.MIMEApplicationJSON {
		return echo.NewHTTPError(http.StatusUnsupportedMediaType, "Content-Type must be application/json")
	}
	return nil
}

func mapProjectError(err error) error {
	switch {
	case errors.Is(err, projects.ErrNotFound):
		return newError(http.StatusNotFound, "not_found", "project not found")
	case errors.Is(err, projects.ErrIdempotencyConflict):
		return newError(http.StatusConflict, "idempotency_conflict", err.Error())
	case errors.Is(err, projects.ErrInvalidLimits),
		errors.Is(err, projects.ErrInvalidRepo),
		errors.Is(err, projects.ErrInvalidInput):
		return newError(http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, projects.ErrInvalidLimit),
		errors.Is(err, projects.ErrInvalidCursor):
		return newError(http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, projects.ErrInvalidState):
		return newError(http.StatusConflict, "invalid_state", err.Error())
	default:
		return err
	}
}

func toProjectResponse(p domain.Project, now time.Time) projectResponse {
	return projectResponse{
		ID:                 p.ID.String(),
		Name:               p.Name,
		Status:             string(p.Status),
		Stage:              p.Stage,
		Autonomy:           string(p.Autonomy),
		MaxTimeSeconds:     p.MaxTimeSeconds,
		MaxCostMicros:      p.MaxCostMicros,
		MaxAttemptsPerGoal: p.MaxAttemptsPerGoal,
		CostMicros:         p.CostMicros,
		TimeUsedSeconds:    p.TimeUsedSeconds(now),
		PRURL:              p.PRURL,
		ArtifactURL:        p.ArtifactURL,
		LastError:          p.LastError,
		CreatedAt:          p.CreatedAt,
		UpdatedAt:          p.UpdatedAt,
	}
}

func deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

func (s *Server) pauseProject(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid project id")
	}
	p, err := s.projects.Pause(c.Request().Context(), ownerID(c), id)
	if err != nil {
		return mapProjectError(err)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: toProjectResponse(p, s.now())})
}

func (s *Server) resumeProject(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid project id")
	}
	p, err := s.projects.Resume(c.Request().Context(), ownerID(c), id)
	if err != nil {
		return mapProjectError(err)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: toProjectResponse(p, s.now())})
}

func (s *Server) cancelProject(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid project id")
	}
	p, err := s.projects.Cancel(c.Request().Context(), ownerID(c), id)
	if err != nil {
		return mapProjectError(err)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: toProjectResponse(p, s.now())})
}

func (s *Server) listEvents(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid project id")
	}
	after := int64(0)
	if raw := c.Request().Header.Get("Last-Event-ID"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return newError(http.StatusBadRequest, "invalid_request", "invalid Last-Event-ID")
		}
		after = n
	}
	if raw := c.QueryParam("after"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return newError(http.StatusBadRequest, "invalid_request", "after must be a non-negative event id")
		}
		after = n
	}
	if strings.Contains(c.Request().Header.Get(echo.HeaderAccept), "text/event-stream") {
		return s.streamEvents(c, id, after)
	}
	events, err := s.projects.ListEvents(c.Request().Context(), ownerID(c), id, after, 200)
	if err != nil {
		return mapProjectError(err)
	}
	out := make([]eventResponse, len(events))
	for i, e := range events {
		out[i] = toEventResponse(e)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: out})
}
