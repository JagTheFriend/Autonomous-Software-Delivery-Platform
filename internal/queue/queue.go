// Package queue wraps River so the API can enqueue jobs in the same transaction
// as the rows they depend on.
package queue

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

type Stage1Args struct {
	ProjectID uuid.UUID `json:"project_id"`
}

func (Stage1Args) Kind() string { return "stage1" }

type Stage1Handler interface {
	RunStage1(ctx context.Context, projectID uuid.UUID) error
}

type stage1Worker struct {
	river.WorkerDefaults[Stage1Args]
	handler Stage1Handler
}

func (w *stage1Worker) Work(ctx context.Context, job *river.Job[Stage1Args]) error {
	return w.handler.RunStage1(ctx, job.Args.ProjectID)
}

type Client struct {
	river *river.Client[pgx.Tx]
}

func New(pool *pgxpool.Pool, handler Stage1Handler, maxWorkers int) (*Client, error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &stage1Worker{handler: handler})

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: maxWorkers},
		},
		Workers: workers,
	})
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}
	return &Client{river: client}, nil
}

func (c *Client) EnqueueStage1(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) error {
	_, err := c.river.InsertTx(ctx, tx, Stage1Args{ProjectID: projectID}, &river.InsertOpts{
		UniqueOpts: river.UniqueOpts{ByArgs: true},
	})
	if err != nil {
		return fmt.Errorf("insert stage1 job: %w", err)
	}
	return nil
}

func (c *Client) Start(ctx context.Context) error {
	return c.river.Start(ctx)
}

func (c *Client) Stop(ctx context.Context) error {
	return c.river.Stop(ctx)
}
