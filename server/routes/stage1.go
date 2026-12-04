// Package routes setup routes for all the stages
package routes

import (
	"net/http"
	"stage1/cmd"

	"github.com/labstack/echo/v5"
)

type Stage1Router struct {
	group  *echo.Group
	stage1 cmd.Stage1Outcomes
}

func NewStage1Router(group *echo.Group) *Stage1Router {
	return &Stage1Router{
		group:  group.Group("/stage-1"),
		stage1: cmd.NewStage1(),
	}
}

func (r *Stage1Router) SetupRoutes() {
	r.group.POST("/projects", r.createProject)
	r.group.GET("/projects/:id", r.getProject)
	r.group.PATCH("/projects/:id", r.updateProject)
	r.group.POST("/projects/:id/approve", r.approveProject)
}

func (r *Stage1Router) createProject(c *echo.Context) error {
	var input cmd.ProjectInput

	// Bind request body
	if err := c.Bind(&input); err != nil {
		return echo.ErrBadRequest.Wrap(err)
	}

	// Validate request
	if err := c.Validate(&input); err != nil {
		return err
	}

	// Create project goals
	id, err := r.stage1.CreateProject(input)
	if err != nil {
		return echo.ErrInternalServerError.Wrap(err)
	}

	return c.JSON(http.StatusCreated, map[string]any{
		"data": id,
	})
}

func (r *Stage1Router) getProject(c *echo.Context) error {
	id := c.Param("id")

	data, err := r.stage1.GetProject(id)
	if err != nil {
		return echo.ErrInternalServerError.Wrap(err)
	}

	return c.JSON(http.StatusOK, data)
}

func (r *Stage1Router) approveProject(c *echo.Context) error {
	id := c.Param("id")

	if err := r.stage1.PlanApprove(id); err != nil {
		return echo.ErrInternalServerError.Wrap(err)
	}

	return c.NoContent(http.StatusOK)
}

func (r *Stage1Router) updateProject(c *echo.Context) error {
	id := c.Param("id")

	if err := r.stage1.UpdateProject(id); err != nil {
		return echo.ErrInternalServerError.Wrap(err)
	}

	return c.NoContent(http.StatusOK)
}
