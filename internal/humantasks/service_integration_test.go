package humantasks_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/humantasks"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

type fakeQueue struct {
	stages []int
	ids    []uuid.UUID
}

func (f *fakeQueue) EnqueueStage(_ context.Context, _ pgx.Tx, stage int, id uuid.UUID) error {
	f.stages = append(f.stages, stage)
	f.ids = append(f.ids, id)
	return nil
}

type fixture struct {
	svc     *humantasks.Service
	store   *store.Store
	queue   *fakeQueue
	owner   string
	project sqlc.Project
}

func setup(t *testing.T) fixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	if testing.Short() {
		t.Skip("skipping database test in -short mode")
	}
	ctx := context.Background()
	st, err := store.New(ctx, url)
	require.NoError(t, err)
	t.Cleanup(st.Close)
	require.NoError(t, store.Migrate(ctx, url, st.Pool))

	owner := "tasks-" + uuid.NewString()
	project, err := st.Queries.CreateProject(ctx, sqlc.CreateProjectParams{
		OwnerID:            owner,
		Name:               "tasks",
		Description:        "human task service integration test",
		Prompt:             "build it",
		AutonomyLevel:      "gated",
		MaxTimeSeconds:     3600,
		MaxCostMicros:      1_000_000,
		MaxAttemptsPerGoal: 3,
		IdempotencyKey:     uuid.NewString(),
		RequestHash:        "hash",
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})
	q := &fakeQueue{}
	return fixture{svc: humantasks.New(st, q), store: st, queue: q, owner: owner, project: project}
}

func (f fixture) openTask(t *testing.T, kind domain.HumanTaskKind, options ...string) sqlc.HumanTask {
	t.Helper()
	ctx := context.Background()
	raw, err := json.Marshal(options)
	require.NoError(t, err)
	task, err := f.store.Queries.CreateHumanTask(ctx, sqlc.CreateHumanTaskParams{
		ProjectID: f.project.ID,
		Kind:      string(kind),
		Context:   []byte(`{}`),
		Options:   raw,
		ExpiresAt: time.Now().Add(time.Hour),
		OnExpire:  "pause",
	})
	require.NoError(t, err)
	return task
}

func (f fixture) setAwaiting(t *testing.T, stage int) {
	t.Helper()
	_, err := f.store.Pool.Exec(context.Background(),
		"UPDATE projects SET status = 'AwaitingHuman', stage = $2 WHERE id = $1", f.project.ID, stage)
	require.NoError(t, err)
}

func TestResolvePlanApprovalIsAtomicAndIdempotent(t *testing.T) {
	f := setup(t)
	f.setAwaiting(t, 2)
	task := f.openTask(t, domain.TaskPlanApproval, "approve", "reject")
	ctx := context.Background()

	_, err := f.svc.Resolve(ctx, "someone-else", task.ID, "approve", "")
	assert.ErrorIs(t, err, humantasks.ErrNotFound)

	_, err = f.svc.Resolve(ctx, f.owner, task.ID, "delete", "")
	assert.ErrorIs(t, err, humantasks.ErrInvalidInput)
	open, err := f.svc.List(ctx, f.owner, "open", 10)
	require.NoError(t, err)
	require.Len(t, open, 1, "a rejected decision must not consume the task")

	resolved, err := f.svc.Resolve(ctx, f.owner, task.ID, "approve", "ship it")
	require.NoError(t, err)
	assert.Equal(t, domain.TaskResolved, resolved.Status)
	assert.Equal(t, []int{2}, f.queue.stages)
	assert.Equal(t, []uuid.UUID{f.project.ID}, f.queue.ids)

	project, err := f.store.Queries.GetProjectByID(ctx, f.project.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.ProjectOngoing), project.Status)
	assert.Equal(t, int16(2), project.Stage)

	events, err := f.store.Queries.ListEvents(ctx, sqlc.ListEventsParams{
		ProjectID: f.project.ID,
		OwnerID:   f.owner,
		Limit:     10,
	})
	require.NoError(t, err)
	var resolvedEvents int
	for _, event := range events {
		if event.Type == string(domain.EventHumanTaskResolved) {
			resolvedEvents++
		}
	}
	assert.Equal(t, 1, resolvedEvents)

	_, err = f.svc.Resolve(ctx, f.owner, task.ID, "approve", "")
	assert.ErrorIs(t, err, humantasks.ErrAlreadyHandled)
	assert.Equal(t, []int{2}, f.queue.stages, "a duplicate resolve must not enqueue again")
}

func TestResolveRejectCancelsProjectAndOpenTasks(t *testing.T) {
	f := setup(t)
	f.setAwaiting(t, 2)
	task := f.openTask(t, domain.TaskPlanApproval, "approve", "reject")
	other := f.openTask(t, domain.TaskFinalReview, "approve", "reject")

	resolved, err := f.svc.Resolve(context.Background(), f.owner, task.ID, "reject", "no")
	require.NoError(t, err)
	assert.Equal(t, domain.TaskResolved, resolved.Status)

	project, err := f.store.Queries.GetProjectByID(context.Background(), f.project.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.ProjectCancelled), project.Status)

	for _, id := range []uuid.UUID{task.ID, other.ID} {
		row, err := f.store.Queries.GetHumanTask(context.Background(), sqlc.GetHumanTaskParams{ID: id, OwnerID: f.owner})
		require.NoError(t, err)
		assert.NotEqual(t, string(domain.TaskOpen), row.Status, "task %s should not stay open", id)
	}
}

func TestListRejectsInvalidFilters(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_, err := f.svc.List(ctx, f.owner, "bogus", 10)
	assert.ErrorIs(t, err, humantasks.ErrInvalidInput)
	_, err = f.svc.List(ctx, f.owner, "", 0)
	assert.ErrorIs(t, err, humantasks.ErrInvalidInput)
	_, err = f.svc.List(ctx, f.owner, "", 101)
	assert.ErrorIs(t, err, humantasks.ErrInvalidInput)
}
