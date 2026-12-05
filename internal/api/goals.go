package api

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/goals"
)

type goalResponse struct {
	ID                 string     `json:"id"`
	ProjectID          string     `json:"project_id"`
	Title              string     `json:"title"`
	Prompt             string     `json:"prompt"`
	AcceptanceCriteria []string   `json:"acceptance_criteria"`
	DependsOn          []string   `json:"depends_on"`
	ExpectedFiles      []string   `json:"expected_files"`
	Status             string     `json:"status"`
	Attempts           int        `json:"attempts"`
	ExtraAttempts      int        `json:"extra_attempts"`
	BranchName         string     `json:"branch_name,omitempty"`
	LastError          *string    `json:"last_error,omitempty"`
	Position           int        `json:"position"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	Tests              []testCase `json:"tests,omitempty"`
	Runs               []testRun  `json:"runs,omitempty"`
}

type testCase struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	FilePath            string    `json:"file_path"`
	AcceptanceCriterion string    `json:"acceptance_criterion"`
	CreatedAt           time.Time `json:"created_at"`
}

type testRun struct {
	ID         string    `json:"id"`
	TestCaseID *string   `json:"test_case_id,omitempty"`
	Status     string    `json:"status"`
	ExitCode   *int32    `json:"exit_code,omitempty"`
	Output     string    `json:"output,omitempty"`
	DurationMs int64     `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
}

type patchGoalRequest struct {
	Title              *string   `json:"title" validate:"omitempty,min=3,max=200"`
	Prompt             *string   `json:"prompt" validate:"omitempty,min=3,max=8000"`
	AcceptanceCriteria *[]string `json:"acceptance_criteria" validate:"omitempty,min=1,max=20,dive,min=1,max=500"`
	ExpectedFiles      *[]string `json:"expected_files" validate:"omitempty,max=50"`
}

type retryGoalRequest struct {
	Guidance      string `json:"guidance" validate:"max=4000"`
	ExtraAttempts int    `json:"extra_attempts" validate:"gte=0,lte=10"`
}

func (s *Server) listGoals(c *echo.Context) error {
	projectID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid project id")
	}
	list, err := s.goals.List(c.Request().Context(), ownerID(c), projectID)
	if err != nil {
		return mapGoalError(err)
	}
	out := make([]goalResponse, len(list))
	for i, g := range list {
		out[i] = toGoalResponse(g)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: out})
}

func (s *Server) getGoal(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid goal id")
	}
	include := c.QueryParam("include")
	details, err := s.goals.Get(
		c.Request().Context(),
		ownerID(c),
		id,
		hasInclude(include, "tests"),
		hasInclude(include, "runs"),
	)
	if err != nil {
		return mapGoalError(err)
	}
	out := toGoalResponse(details.Goal)
	for _, t := range details.Tests {
		out.Tests = append(out.Tests, toTestCaseResponse(t))
	}
	for _, r := range details.Runs {
		out.Runs = append(out.Runs, toTestRunResponse(r))
	}
	return c.JSON(http.StatusOK, dataResponse{Data: out})
}

func (s *Server) patchGoal(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid goal id")
	}
	if err := requireJSON(c); err != nil {
		return err
	}
	var req patchGoalRequest
	if err := c.Bind(&req); err != nil {
		return err
	}
	if err := c.Validate(&req); err != nil {
		return err
	}
	if req.Title == nil && req.Prompt == nil && req.AcceptanceCriteria == nil && req.ExpectedFiles == nil {
		return newError(http.StatusBadRequest, "invalid_request", "at least one field is required")
	}
	g, err := s.goals.Patch(c.Request().Context(), ownerID(c), id, goals.PatchInput{
		Title:              req.Title,
		Prompt:             req.Prompt,
		AcceptanceCriteria: req.AcceptanceCriteria,
		ExpectedFiles:      req.ExpectedFiles,
	})
	if err != nil {
		return mapGoalError(err)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: toGoalResponse(g)})
}

func (s *Server) retryGoal(c *echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return newError(http.StatusBadRequest, "invalid_request", "invalid goal id")
	}
	var req retryGoalRequest
	if err := c.Bind(&req); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if err := c.Validate(&req); err != nil {
		return err
	}
	g, err := s.goals.Retry(c.Request().Context(), ownerID(c), id, req.Guidance, req.ExtraAttempts)
	if err != nil {
		return mapGoalError(err)
	}
	return c.JSON(http.StatusOK, dataResponse{Data: toGoalResponse(g)})
}

func toGoalResponse(g domain.Goal) goalResponse {
	out := goalResponse{
		ID:                 g.ID.String(),
		ProjectID:          g.ProjectID.String(),
		Title:              g.Title,
		Prompt:             g.Prompt,
		AcceptanceCriteria: g.AcceptanceCriteria,
		ExpectedFiles:      g.ExpectedFiles,
		Status:             string(g.Status),
		Attempts:           g.Attempts,
		ExtraAttempts:      g.ExtraAttempts,
		BranchName:         g.BranchName,
		LastError:          g.LastError,
		Position:           g.Position,
		CreatedAt:          g.CreatedAt,
		UpdatedAt:          g.UpdatedAt,
	}
	out.DependsOn = make([]string, len(g.DependsOn))
	for i, d := range g.DependsOn {
		out.DependsOn[i] = d.String()
	}
	if out.AcceptanceCriteria == nil {
		out.AcceptanceCriteria = []string{}
	}
	if out.ExpectedFiles == nil {
		out.ExpectedFiles = []string{}
	}
	return out
}

func toTestCaseResponse(t domain.TestCase) testCase {
	return testCase{
		ID:                  t.ID.String(),
		Name:                t.Name,
		FilePath:            t.FilePath,
		AcceptanceCriterion: t.AcceptanceCriterion,
		CreatedAt:           t.CreatedAt,
	}
}

func toTestRunResponse(r domain.TestRun) testRun {
	out := testRun{
		ID:         r.ID.String(),
		Status:     string(r.Status),
		ExitCode:   r.ExitCode,
		Output:     r.Output,
		DurationMs: r.DurationMs,
		CreatedAt:  r.CreatedAt,
	}
	if r.TestCaseID != nil {
		id := r.TestCaseID.String()
		out.TestCaseID = &id
	}
	return out
}

func mapGoalError(err error) error {
	switch {
	case errors.Is(err, goals.ErrNotFound):
		return newError(http.StatusNotFound, "not_found", "goal not found")
	case errors.Is(err, goals.ErrInvalidState):
		return newError(http.StatusConflict, "invalid_state", err.Error())
	case errors.Is(err, goals.ErrInvalidInput):
		return newError(http.StatusUnprocessableEntity, "validation_failed", err.Error())
	default:
		return err
	}
}

func hasInclude(raw, want string) bool {
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == want {
			return true
		}
	}
	return false
}
