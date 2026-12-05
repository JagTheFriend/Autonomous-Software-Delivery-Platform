package projects_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/events"
	"jagthefriend/ocds/internal/projects"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

type fakeQueue struct {
	ids []uuid.UUID
}

func (f *fakeQueue) EnqueueStage(_ context.Context, _ pgx.Tx, _ int, id uuid.UUID) error {
	f.ids = append(f.ids, id)
	return nil
}

func setup(t *testing.T) (*projects.Service, *store.Store, *fakeQueue, context.Context) {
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

	q := &fakeQueue{}
	svc := projects.New(st, events.Writer{}, q, projects.Options{
		Defaults: domain.Limits{MaxTimeSeconds: 100, MaxCostMicros: 1000, MaxAttemptsPerGoal: 3},
		Max:      domain.Limits{MaxTimeSeconds: 200, MaxCostMicros: 2000, MaxAttemptsPerGoal: 5},
	})
	return svc, st, q, ctx
}

func input(prompt string) projects.CreateInput {
	return projects.CreateInput{
		Name:        "hello-service",
		Description: "A tiny HTTP service for the smoke test.",
		Prompt:      prompt,
		Autonomy:    domain.AutonomyGated,
		RepoURL:     "https://github.com/example/hello.git",
	}
}

func TestCreateIsIdempotentAndGuarded(t *testing.T) {
	svc, st, q, ctx := setup(t)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})

	first, err := svc.Create(ctx, owner, "key-1", input("build the service"))
	require.NoError(t, err)
	assert.Equal(t, domain.ProjectStarting, first.Status)
	assert.Equal(t, 1, first.Stage)
	assert.Equal(t, int64(100), first.MaxTimeSeconds)
	assert.Len(t, q.ids, 1)

	var eventCount, repoCount int
	require.NoError(t, st.Pool.QueryRow(ctx, "SELECT count(*) FROM events WHERE project_id = $1", first.ID).Scan(&eventCount))
	require.NoError(t, st.Pool.QueryRow(ctx, "SELECT count(*) FROM repositories WHERE project_id = $1", first.ID).Scan(&repoCount))
	assert.Equal(t, 1, eventCount)
	assert.Equal(t, 1, repoCount)

	second, err := svc.Create(ctx, owner, "key-1", input("build the service"))
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)
	assert.Len(t, q.ids, 1)
	require.NoError(t, st.Pool.QueryRow(ctx, "SELECT count(*) FROM events WHERE project_id = $1", first.ID).Scan(&eventCount))
	assert.Equal(t, 1, eventCount)

	_, err = svc.Create(ctx, owner, "key-1", input("a different prompt"))
	assert.ErrorIs(t, err, projects.ErrIdempotencyConflict)

	rows, err := st.Queries.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
		ID:         first.ID,
		ToStatus:   string(domain.ProjectPlanning),
		FromStatus: string(domain.ProjectStarting),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), rows)

	rows, err = st.Queries.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
		ID:         first.ID,
		ToStatus:   string(domain.ProjectPlanning),
		FromStatus: string(domain.ProjectStarting),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(0), rows)

	_, err = svc.Get(ctx, "someone-else", first.ID)
	assert.ErrorIs(t, err, projects.ErrNotFound)

	got, err := svc.Get(ctx, owner, first.ID)
	require.NoError(t, err)
	assert.Equal(t, first.ID, got.ID)
	assert.Equal(t, domain.ProjectPlanning, got.Status)
}

func TestListCursor(t *testing.T) {
	svc, st, _, ctx := setup(t)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})

	created := make(map[uuid.UUID]bool)
	for i, key := range []string{"key-1", "key-2", "key-3"} {
		p, err := svc.Create(ctx, owner, key, input("build service "+key))
		require.NoError(t, err)
		created[p.ID] = true
		assert.Equal(t, i+1, len(created))
	}

	page1, cursor, err := svc.List(ctx, owner, "", 2)
	require.NoError(t, err)
	assert.Len(t, page1, 2)
	assert.NotEmpty(t, cursor)

	page2, cursor2, err := svc.List(ctx, owner, cursor, 2)
	require.NoError(t, err)
	assert.Len(t, page2, 1)
	assert.Empty(t, cursor2)

	seen := map[uuid.UUID]bool{}
	for _, p := range append(page1, page2...) {
		assert.True(t, created[p.ID])
		assert.False(t, seen[p.ID], "duplicate project across pages")
		seen[p.ID] = true
	}
	assert.Len(t, seen, 3)

	_, _, err = svc.List(ctx, owner, "bad-cursor", 2)
	assert.True(t, errors.Is(err, projects.ErrInvalidCursor))
}
