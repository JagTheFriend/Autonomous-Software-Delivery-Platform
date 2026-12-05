package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/humantasks"
)

type humanTaskResponse struct {
	ID         string         `json:"id"`
	ProjectID  string         `json:"project_id"`
	GoalID     *string        `json:"goal_id,omitempty"`
	Kind       string         `json:"kind"`
	Status     string         `json:"status"`
	Context    map[string]any `json:"context"`
	Options    []string       `json:"options"`
	ExpiresAt  time.Time      `json:"expires_at"`
	OnExpire   string         `json:"on_expire"`
	ResolvedBy *string        `json:"resolved_by,omitempty"`
	Decision   *string        `json:"decision,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type resolveTaskRequest struct {
	Decision string `json:"decision" validate:"required,max=40"`
	Note     string `json:"note" validate:"max=4000"`
}

func (s *Server) listHumanTasks(c *echo.Context) error {
	limit := 50
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 100 {
			return newError(http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
		}
		limit = n
	}
	list, err := s.humanTasks.List(c.Request().Context(), ownerID(c), c.QueryParam("status"), limit)
	if err != nil {
		return mapHumanTaskError(err)
	}
	out := make([]humanTaskResponse, len(list))
	for i, t := range list {
		out[i] = toHumanTaskResponse(t)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: out})
}

func (s *Server) resolveHumanTask(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid human task id")
	}
	if err := requireJSON(c); err != nil {
		return err
	}
	var req resolveTaskRequest
	if err := c.Bind(&req); err != nil {
		return err
	}
	if err := c.Validate(&req); err != nil {
		return err
	}
	task, err := s.humanTasks.Resolve(c.Request().Context(), ownerID(c), id, req.Decision, req.Note)
	if err != nil {
		return mapHumanTaskError(err)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: toHumanTaskResponse(task)})
}

func toHumanTaskResponse(t domain.HumanTask) humanTaskResponse {
	out := humanTaskResponse{
		ID:         t.ID.String(),
		ProjectID:  t.ProjectID.String(),
		Kind:       string(t.Kind),
		Status:     string(t.Status),
		Context:    t.Context,
		Options:    t.Options,
		ExpiresAt:  t.ExpiresAt,
		OnExpire:   t.OnExpire,
		ResolvedBy: t.ResolvedBy,
		Decision:   t.Decision,
		CreatedAt:  t.CreatedAt,
		UpdatedAt:  t.UpdatedAt,
	}
	if t.GoalID != nil {
		id := t.GoalID.String()
		out.GoalID = &id
	}
	if out.Context == nil {
		out.Context = map[string]any{}
	}
	if out.Options == nil {
		out.Options = []string{}
	}
	return out
}

func mapHumanTaskError(err error) error {
	switch {
	case errors.Is(err, humantasks.ErrNotFound):
		return newError(http.StatusNotFound, "not_found", "human task not found")
	case errors.Is(err, humantasks.ErrAlreadyHandled):
		return newError(http.StatusConflict, "invalid_state", err.Error())
	case errors.Is(err, humantasks.ErrInvalidInput):
		return newError(http.StatusUnprocessableEntity, "validation_failed", err.Error())
	default:
		return err
	}
}
