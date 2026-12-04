// Package api exposes the HTTP API and owns the JSON error contract.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"jagthefriend/ocds/internal/config"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/projects"
)

type ProjectService interface {
	Create(ctx context.Context, ownerID, idempotencyKey string, in projects.CreateInput) (domain.Project, error)
	Get(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error)
	List(ctx context.Context, ownerID, cursor string, limit int) ([]domain.Project, string, error)
}

type Pinger interface {
	Ping(ctx context.Context) error
}

type Server struct {
	cfg      config.Config
	projects ProjectService
	db       Pinger
	logger   *slog.Logger
	now      func() time.Time
}

func New(cfg config.Config, projectService ProjectService, db Pinger, logger *slog.Logger, now func() time.Time) *echo.Echo {
	if now == nil {
		now = time.Now
	}
	s := &Server{cfg: cfg, projects: projectService, db: db, logger: logger, now: now}

	e := echo.NewWithConfig(echo.Config{
		Logger:           logger,
		HTTPErrorHandler: HTTPErrorHandler(logger),
		Validator:        NewValidator(),
	})
	e.Use(middleware.RequestID())
	e.Use(middleware.Recover())
	e.Use(middleware.BodyLimit(cfg.MaxBodyBytes))
	e.Use(requestLogger(logger))

	e.GET("/healthz", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})
	e.GET("/readyz", func(c *echo.Context) error {
		ctx, cancel := context.WithTimeout(c.Request().Context(), 2*time.Second)
		defer cancel()
		if err := s.db.Ping(ctx); err != nil {
			return echo.NewHTTPError(http.StatusServiceUnavailable, "database unavailable")
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "ready"})
	})

	v1 := e.Group("/api/v1")
	v1.Use(s.auth)
	v1.POST("/projects", s.createProject)
	v1.GET("/projects", s.listProjects)
	v1.GET("/projects/:id", s.getProject)

	return e
}

func requestLogger(logger *slog.Logger) echo.MiddlewareFunc {
	return middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogLatency:   true,
		LogMethod:    true,
		LogURIPath:   true,
		LogStatus:    true,
		LogRequestID: true,
		HandleError:  true,
		LogValuesFunc: func(_ *echo.Context, v middleware.RequestLoggerValues) error {
			logger.Info("request",
				"method", v.Method,
				"path", v.URIPath,
				"status", v.Status,
				"latency", v.Latency,
				"request_id", v.RequestID,
			)
			return nil
		},
	})
}
