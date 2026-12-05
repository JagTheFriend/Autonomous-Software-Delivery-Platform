package goals_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/goals"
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

func setup(t *testing.T) (*goals.Service, *store.Store, *fakeQueue, string, domain.Project, domain.Goal) {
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

	owner := "goals-" + uuid.NewString()
	projectRow, err := st.Queries.CreateProject(ctx, sqlc.CreateProjectParams{
		OwnerID:            owner,
		Name:               "goals",
		Description:        "goals service integration test",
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
	criteria, _ := json.Marshal([]string{"it works"})
	goalRow, err := st.Queries.CreateGoal(ctx, sqlc.CreateGoalParams{
		ID:                 uuid.New(),
		ProjectID:          projectRow.ID,
		Title:              "feature",
		Prompt:             "add the feature",
		AcceptanceCriteria: criteria,
		DependsOn:          []uuid.UUID{},
		ExpectedFiles:      []string{},
		Status:             string(domain.GoalBlocked),
		Position:           0,
	})
	require.NoError(t, err)

	q := &fakeQueue{}
	return goals.New(st, q), st, q, owner, store.ProjectFromRow(projectRow), store.GoalFromRow(goalRow)
}

func TestRetryRequiresBlockedGoalAndResumesProject(t *testing.T) {
	svc, st, q, owner, project, goal := setup(t)
	ctx := context.Background()

	_, err := svc.Retry(ctx, "someone-else", goal.ID, "", 0)
	assert.ErrorIs(t, err, goals.ErrNotFound)

	_, err = st.Pool.Exec(ctx, "UPDATE projects SET status = 'AwaitingHuman', stage = 3 WHERE id = $1", project.ID)
	require.NoError(t, err)

	updated, err := svc.Retry(ctx, owner, goal.ID, "try harder", 2)
	require.NoError(t, err)
	assert.Equal(t, domain.GoalReady, updated.Status)
	assert.Equal(t, 2, updated.ExtraAttempts)
	assert.Equal(t, "try harder", updated.Guidance)
	assert.Equal(t, []int{3}, q.stages)
	assert.Equal(t, []uuid.UUID{project.ID}, q.ids)

	row, err := st.Queries.GetProjectByID(ctx, project.ID)
	require.NoError(t, err)
	assert.Equal(t, string(domain.ProjectOngoing), row.Status)

	_, err = svc.Retry(ctx, owner, goal.ID, "", 0)
	assert.ErrorIs(t, err, goals.ErrInvalidState)
}

func TestPatchGoalAndIncludeDetails(t *testing.T) {
	svc, st, _, owner, project, goal := setup(t)
	ctx := context.Background()

	title := "renamed feature"
	criteria := []string{"new criterion"}
	_, err := st.Pool.Exec(ctx, "UPDATE goals SET status = 'Ready' WHERE id = $1", goal.ID)
	require.NoError(t, err)
	_, err = svc.Patch(ctx, owner, goal.ID, goals.PatchInput{Title: &title, AcceptanceCriteria: &criteria})
	assert.ErrorIs(t, err, goals.ErrInvalidState, "goal is ready and project is not awaiting human")

	_, err = st.Pool.Exec(ctx, "UPDATE projects SET status = 'AwaitingHuman' WHERE id = $1", project.ID)
	require.NoError(t, err)
	updated, err := svc.Patch(ctx, owner, goal.ID, goals.PatchInput{Title: &title, AcceptanceCriteria: &criteria})
	require.NoError(t, err)
	assert.Equal(t, title, updated.Title)
	assert.Equal(t, criteria, updated.AcceptanceCriteria)

	_, err = st.Queries.CreateTestCase(ctx, sqlc.CreateTestCaseParams{
		GoalID:              goal.ID,
		Name:                "works",
		FilePath:            "feature_test.go",
		AcceptanceCriterion: "it works",
	})
	require.NoError(t, err)
	_, err = st.Queries.CreateTestRun(ctx, sqlc.CreateTestRunParams{GoalID: goal.ID, Status: "failed"})
	require.NoError(t, err)

	details, err := svc.Get(ctx, owner, goal.ID, true, true)
	require.NoError(t, err)
	assert.Equal(t, title, details.Goal.Title)
	require.Len(t, details.Tests, 1)
	require.Len(t, details.Runs, 1)

	_, err = svc.Get(ctx, "someone-else", goal.ID, false, false)
	assert.ErrorIs(t, err, goals.ErrNotFound)
}
