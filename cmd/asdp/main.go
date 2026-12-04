package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/labstack/echo/v5"

	"jagthefriend/ocds/internal/api"
	"jagthefriend/ocds/internal/config"
	"jagthefriend/ocds/internal/events"
	"jagthefriend/ocds/internal/orchestrator"
	"jagthefriend/ocds/internal/projects"
	"jagthefriend/ocds/internal/queue"
	"jagthefriend/ocds/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := store.Migrate(ctx, cfg.DatabaseURL, st.Pool); err != nil {
			return err
		}
		logger.Info("migrations applied")
		return nil
	}
	if err := cfg.ValidateServer(); err != nil {
		return err
	}
	if cfg.AutoMigrate {
		if err := store.Migrate(ctx, cfg.DatabaseURL, st.Pool); err != nil {
			return err
		}
	}

	orch := orchestrator.New(logger)
	queueClient, err := queue.New(st.Pool, orch, cfg.MaxWorkers)
	if err != nil {
		return err
	}
	if err := queueClient.Start(ctx); err != nil {
		return err
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := queueClient.Stop(stopCtx); err != nil {
			logger.Error("stop river", "error", err)
		}
	}()

	service := projects.New(st, events.Writer{}, queueClient, projects.Options{
		Defaults: cfg.Defaults,
		Max:      cfg.MaxLimits,
	})
	server := api.New(cfg, service, st, logger, time.Now)

	logger.Info("starting asdp", "address", cfg.Addr, "owner", cfg.OwnerID)
	sc := echo.StartConfig{
		Address:         cfg.Addr,
		HideBanner:      true,
		GracefulTimeout: 10 * time.Second,
	}
	if err := sc.Start(ctx, server); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("asdp stopped")
	return nil
}
