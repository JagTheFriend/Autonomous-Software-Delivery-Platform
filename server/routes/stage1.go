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
	if err := r.stage1.CreateGoals(input); err != nil {
		return echo.ErrInternalServerError.Wrap(err)
	}

	return c.JSON(http.StatusCreated, map[string]any{
		"message": "Project created successfully",
		"data":    input,
	})
}

func (r *Stage1Router) getProject(c *echo.Context) error {
	id := c.Param("id")

	return c.JSON(http.StatusOK, map[string]string{
		"id": id,
	})
}

func (r *Stage1Router) updateProject(c *echo.Context) error {
	id := c.Param("id")

	return c.JSON(http.StatusOK, map[string]string{
		"message": "Project updated",
		"id":      id,
	})
}

func (r *Stage1Router) approveProject(c *echo.Context) error {
	id := c.Param("id")

	return c.JSON(http.StatusOK, map[string]string{
		"message": "Project approved",
		"id":      id,
	})
}
