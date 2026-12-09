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

	"jagthefriend/ocds"
	"jagthefriend/ocds/internal/config"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/goals"
	"jagthefriend/ocds/internal/projects"
)

type ProjectService interface {
	Create(ctx context.Context, ownerID, idempotencyKey string, in projects.CreateInput) (domain.Project, error)
	Get(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error)
	List(ctx context.Context, ownerID, cursor string, limit int) ([]domain.Project, string, error)
	Pause(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error)
	Resume(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error)
	Cancel(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error)
	ListEvents(ctx context.Context, ownerID string, id uuid.UUID, afterID int64, limit int) ([]domain.EventRecord, error)
}

type GoalService interface {
	List(ctx context.Context, ownerID string, projectID uuid.UUID) ([]domain.Goal, error)
	Get(ctx context.Context, ownerID string, id uuid.UUID, includeTests, includeRuns bool) (goals.Details, error)
	Patch(ctx context.Context, ownerID string, id uuid.UUID, in goals.PatchInput) (domain.Goal, error)
	Retry(ctx context.Context, ownerID string, id uuid.UUID, guidance string, extraAttempts int) (domain.Goal, error)
}

type HumanTaskService interface {
	List(ctx context.Context, ownerID, status string, limit int) ([]domain.HumanTask, error)
	Resolve(ctx context.Context, ownerID string, id uuid.UUID, decision, note string) (domain.HumanTask, error)
}

type Pinger interface {
	Ping(ctx context.Context) error
}

// Telemetry is implemented by the observability package. It is optional so
// tests can pass nil.
type Telemetry interface {
	Middleware() echo.MiddlewareFunc
	MetricsHandler() http.Handler
}

type Server struct {
	cfg        config.Config
	projects   ProjectService
	goals      GoalService
	humanTasks HumanTaskService
	db         Pinger
	logger     *slog.Logger
	now        func() time.Time
	telemetry  Telemetry
}

func New(cfg config.Config, projectService ProjectService, goalService GoalService, humanTaskService HumanTaskService, db Pinger, logger *slog.Logger, now func() time.Time, telemetry Telemetry) *echo.Echo {
	if now == nil {
		now = time.Now
	}
	s := &Server{
		cfg:        cfg,
		projects:   projectService,
		goals:      goalService,
		humanTasks: humanTaskService,
		db:         db,
		logger:     logger,
		now:        now,
		telemetry:  telemetry,
	}

	e := echo.NewWithConfig(echo.Config{
		Logger:           logger,
		HTTPErrorHandler: HTTPErrorHandler(logger),
		Validator:        NewValidator(),
		// Without this, Group.Use registers a /* 404 route that shadows the
		// router's method-not-allowed handling, so wrong methods return 404.
		NoGroupAutoRegister404Routes: true,
	})
	e.Use(middleware.RequestID())
	e.Use(middleware.Recover())
	e.Use(middleware.BodyLimit(cfg.MaxBodyBytes))
	if telemetry != nil {
		e.Use(telemetry.Middleware())
	}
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
	if telemetry != nil {
		e.GET("/metrics", echo.WrapHandler(telemetry.MetricsHandler()))
	}
	e.GET("/openapi.yaml", func(c *echo.Context) error {
		return c.Blob(http.StatusOK, "application/yaml", ocds.OpenAPISpec)
	})
	e.GET("/docs", func(c *echo.Context) error {
		return c.HTML(http.StatusOK, swaggerUI)
	})

	v1 := e.Group("/api/v1")
	v1.Use(s.auth)
	v1.POST("/projects", s.createProject)
	v1.GET("/projects", s.listProjects)
	v1.GET("/projects/:id", s.getProject)
	v1.POST("/projects/:id/pause", s.pauseProject)
	v1.POST("/projects/:id/resume", s.resumeProject)
	v1.POST("/projects/:id/cancel", s.cancelProject)
	v1.GET("/projects/:id/goals", s.listGoals)
	v1.GET("/projects/:id/events", s.listEvents)
	v1.GET("/goals/:id", s.getGoal)
	v1.PATCH("/goals/:id", s.patchGoal)
	v1.POST("/goals/:id/retry", s.retryGoal)
	v1.GET("/human-tasks", s.listHumanTasks)
	v1.POST("/human-tasks/:id/resolve", s.resolveHumanTask)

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
