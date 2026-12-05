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

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/api"
	"jagthefriend/ocds/internal/codehost"
	"jagthefriend/ocds/internal/config"
	"jagthefriend/ocds/internal/delivery"
	"jagthefriend/ocds/internal/events"
	"jagthefriend/ocds/internal/git"
	"jagthefriend/ocds/internal/goals"
	"jagthefriend/ocds/internal/humantasks"
	"jagthefriend/ocds/internal/llm"
	"jagthefriend/ocds/internal/observability"
	"jagthefriend/ocds/internal/orchestrator"
	"jagthefriend/ocds/internal/projects"
	"jagthefriend/ocds/internal/queue"
	"jagthefriend/ocds/internal/sandbox"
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

	obs, err := observability.New(ctx, observability.Config{
		ServiceName: cfg.OTEL.ServiceName,
		Endpoint:    cfg.OTEL.Endpoint,
		Insecure:    cfg.OTEL.Insecure,
		SampleRatio: cfg.OTEL.SampleRatio,
	})
	if err != nil {
		return err
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := obs.Shutdown(shutdownCtx); err != nil {
			logger.Error("shutdown observability", "error", err)
		}
	}()

	llmClient, err := newLLM(cfg)
	if err != nil {
		return err
	}

	queueClient, err := queue.New(st.Pool, cfg.MaxWorkers)
	if err != nil {
		return err
	}

	var host codehost.Client
	if cfg.GitHub.Token != "" {
		host = codehost.NewGitHub(codehost.GitHubConfig{
			Token:        cfg.GitHub.Token,
			Owner:        cfg.GitHub.Owner,
			TemplateRepo: cfg.GitHub.TemplateRepo,
		})
	}
	var artifactStore delivery.Store
	if cfg.S3.Enabled() {
		artifactStore = delivery.NewS3(delivery.S3Config{
			Endpoint:   cfg.S3.Endpoint,
			Bucket:     cfg.S3.Bucket,
			AccessKey:  cfg.S3.AccessKey,
			SecretKey:  cfg.S3.SecretKey,
			Region:     cfg.S3.Region,
			UseSSL:     cfg.S3.UseSSL,
			PresignTTL: cfg.S3.PresignTTL,
		})
	}

	engine := orchestrator.New(orchestrator.Deps{
		Store:    st,
		Events:   events.Writer{},
		Queue:    queueClient,
		Planner:  agents.NewPlanner(llmClient, cfg.LLM.MaxTokens, cfg.MaxGoals),
		Tester:   agents.NewTester(llmClient, cfg.LLM.MaxTokens),
		Worker:   agents.NewWorker(llmClient, cfg.LLM.MaxTokens),
		Resolver: agents.NewResolver(llmClient, cfg.LLM.MaxTokens),
		Git:      git.New(),
		Sandbox: sandbox.NewDocker(sandbox.DockerConfig{
			Image:          cfg.Sandbox.Image,
			MemoryMB:       cfg.Sandbox.MemoryMB,
			CPUs:           cfg.Sandbox.CPUs,
			PIDs:           cfg.Sandbox.PIDs,
			UID:            cfg.Sandbox.UID,
			GID:            cfg.Sandbox.GID,
			DefaultTimeout: cfg.Sandbox.Timeout,
		}),
		Codehost: host,
		Delivery: artifactStore,
		Logger:   logger,
		Config: orchestrator.Config{
			DataDir:        cfg.DataDir,
			HostDataDir:    cfg.HostDataDir,
			MaxWorkers:     cfg.MaxWorkers,
			PlanRetries:    cfg.PlanRetries,
			TestRegens:     cfg.TestRegens,
			MaxGoals:       cfg.MaxGoals,
			HumanTaskTTL:   cfg.HumanTaskTTL,
			AgentTimeout:   cfg.AgentTimeout,
			SandboxTimeout: cfg.Sandbox.Timeout,
			GitHubToken:    cfg.GitHub.Token,
			GitHubOwner:    cfg.GitHub.Owner,
		},
		Metrics: obs.Metrics,
	})
	queueClient.SetHandler(engine)
	queueClient.SetMetrics(obs.Metrics)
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

	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := engine.ExpireTasks(ctx); err != nil {
					logger.Error("expire human tasks", "error", err)
				}
			}
		}
	}()

	projectService := projects.New(st, events.Writer{}, queueClient, projects.Options{
		Defaults: cfg.Defaults,
		Max:      cfg.MaxLimits,
	})
	goalService := goals.New(st, queueClient)
	humanTaskService := humantasks.New(st, queueClient)

	server := api.New(cfg, projectService, goalService, humanTaskService, st, logger, time.Now, obs)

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

func newLLM(cfg config.Config) (llm.Client, error) {
	switch cfg.LLM.Provider {
	case "fake":
		return llm.Demo(), nil
	case "anthropic":
		return llm.NewAnthropic(llm.AnthropicConfig{
			APIKey:    cfg.LLM.APIKey,
			Model:     cfg.LLM.Model,
			MaxTokens: cfg.LLM.MaxTokens,
			Pricing:   llm.Pricing{InputPerMTok: cfg.LLM.InputPerMTok, OutputPerMTok: cfg.LLM.OutputPerMTok},
			Timeout:   cfg.LLM.RequestTimeout,
		}), nil
	default:
		return nil, errors.New("unsupported llm provider")
	}
}
