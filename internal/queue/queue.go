// Package queue wraps River so API and orchestrator transactions can enqueue
// work atomically with the rows they depend on.
package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type StageArgs struct {
	ProjectID uuid.UUID `json:"project_id"`
	Stage     int       `json:"stage"`
}

func (StageArgs) Kind() string { return "pipeline" }

type StageHandler interface {
	RunStage(ctx context.Context, stage int, projectID uuid.UUID) error
}

// Metrics is the subset of the observability package used here.
type Metrics interface {
	ObserveJob(stage int, d time.Duration, failed bool)
}

type stageWorker struct {
	river.WorkerDefaults[StageArgs]
	client *Client
}

func (w *stageWorker) Work(ctx context.Context, job *river.Job[StageArgs]) error {
	handler := w.client.handler
	if handler == nil {
		return fmt.Errorf("stage handler is not configured")
	}
	started := time.Now()
	ctx, span := otel.Tracer("jagthefriend/ocds").Start(ctx, "pipeline.stage",
		trace.WithAttributes(
			attribute.Int("asdp.stage", job.Args.Stage),
			attribute.String("asdp.project_id", job.Args.ProjectID.String()),
		))
	defer span.End()
	err := handler.RunStage(ctx, job.Args.Stage, job.Args.ProjectID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	if w.client.metrics != nil {
		w.client.metrics.ObserveJob(job.Args.Stage, time.Since(started), err != nil)
	}
	return err
}

type Client struct {
	river   *river.Client[pgx.Tx]
	handler StageHandler
	metrics Metrics
}

func New(pool *pgxpool.Pool, maxWorkers int) (*Client, error) {
	c := &Client{}
	workers := river.NewWorkers()
	river.AddWorker(workers, &stageWorker{client: c})

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: maxWorkers},
		},
		Workers: workers,
	})
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}
	c.river = client
	return c, nil
}

// SetHandler wires the orchestrator before the queue is started.
func (c *Client) SetHandler(handler StageHandler) {
	c.handler = handler
}

func (c *Client) SetMetrics(metrics Metrics) {
	c.metrics = metrics
}

// EnqueueStage inserts a job inside tx. Only active job states participate in
// uniqueness so a stage can be enqueued again after the previous job finished.
func (c *Client) EnqueueStage(ctx context.Context, tx pgx.Tx, stage int, projectID uuid.UUID) error {
	_, err := c.river.InsertTx(ctx, tx, StageArgs{ProjectID: projectID, Stage: stage}, &river.InsertOpts{
		UniqueOpts: river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStatePending,
				rivertype.JobStateRunning,
				rivertype.JobStateScheduled,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("insert stage %d job: %w", stage, err)
	}
	return nil
}

func (c *Client) Start(ctx context.Context) error {
	return c.river.Start(ctx)
}

func (c *Client) Stop(ctx context.Context) error {
	return c.river.Stop(ctx)
}
