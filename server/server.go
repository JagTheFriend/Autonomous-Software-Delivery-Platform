package main

import (
	"context"
	"net/http"
	"server/routes"
	"server/validator"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

func main() {
	// Echo instance
	e := echo.New()

	// Register validator
	e.Validator = validator.New()

	// Middleware
	e.Use(middleware.RequestLogger())
	e.Use(middleware.Recover())

	group := e.Group("/api")

	group.GET("/health", func(c *echo.Context) error {
		return c.String(http.StatusOK, "Hello, World!\n")
	})

	stage1 := routes.NewStage1Router(group)
	stage1.SetupRoutes()

	// Start server
	sc := echo.StartConfig{Address: ":8000"}
	if err := sc.Start(context.Background(), e); err != nil {
		e.Logger.Error("failed to start server", "error", err)
	}
}
