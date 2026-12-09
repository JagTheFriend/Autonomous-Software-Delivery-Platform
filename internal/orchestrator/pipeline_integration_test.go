package orchestrator_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/events"
	"jagthefriend/ocds/internal/git"
	"jagthefriend/ocds/internal/goals"
	"jagthefriend/ocds/internal/humantasks"
	"jagthefriend/ocds/internal/llm"
	"jagthefriend/ocds/internal/orchestrator"
	"jagthefriend/ocds/internal/projects"
	"jagthefriend/ocds/internal/sandbox"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

type fakeQueue struct {
	stages []int
}

func (f *fakeQueue) EnqueueStage(_ context.Context, _ pgx.Tx, stage int, _ uuid.UUID) error {
	f.stages = append(f.stages, stage)
	return nil
}

type env struct {
	st     *store.Store
	engine *orchestrator.Engine
	queue  *fakeQueue
	data   string
	ctx    context.Context
}

func setupEnv(t *testing.T) (*env, *projects.Service, *humantasks.Service) {
	t.Helper()
	sb := &sandbox.Fake{Handler: func(spec sandbox.Spec) sandbox.Result {
		if _, err := os.Stat(filepath.Join(spec.HostWorktree, "feature.txt")); err == nil {
			return sandbox.Result{ExitCode: 0}
		}
		return sandbox.Result{ExitCode: 1, Output: "feature.txt missing"}
	}}
	return setupEnvWith(t, sb)
}

func setupEnvWith(t *testing.T, sb sandbox.Runner) (*env, *projects.Service, *humantasks.Service) {
	t.Helper()
	return setupEnvFull(t, sb, llm.Demo())
}

func setupEnvFull(t *testing.T, sb sandbox.Runner, client llm.Client) (*env, *projects.Service, *humantasks.Service) {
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

	data := t.TempDir()
	q := &fakeQueue{}
	engine := orchestrator.New(orchestrator.Deps{
		Store:    st,
		Events:   events.Writer{},
		Queue:    q,
		Planner:  agents.NewPlanner(client, 1024, 10),
		Tester:   agents.NewTester(client, 1024),
		Worker:   agents.NewWorker(client, 1024),
		Resolver: agents.NewResolver(client, 1024),
		Git:      git.New(),
		Sandbox:  sb,
		Config: orchestrator.Config{
			DataDir:        data,
			HostDataDir:    data,
			MaxGoals:       10,
			PlanRetries:    1,
			TestRegens:     1,
			HumanTaskTTL:   24 * time.Hour,
			AgentTimeout:   time.Minute,
			SandboxTimeout: time.Minute,
		},
	})
	svc := projects.New(st, events.Writer{}, q, projects.Options{
		Defaults: domain.Limits{MaxTimeSeconds: 3600, MaxCostMicros: 1_000_000, MaxAttemptsPerGoal: 3},
		Max:      domain.Limits{MaxTimeSeconds: 7200, MaxCostMicros: 2_000_000, MaxAttemptsPerGoal: 5},
	})
	tasks := humantasks.New(st, q)
	return &env{st: st, engine: engine, queue: q, data: data, ctx: ctx}, svc, tasks
}

func (e *env) project(t *testing.T, id uuid.UUID) domain.Project {
	t.Helper()
	row, err := e.st.Queries.GetProjectByID(e.ctx, id)
	require.NoError(t, err)
	return store.ProjectFromRow(row)
}

func (e *env) openTask(t *testing.T, projectID uuid.UUID, kind domain.HumanTaskKind) domain.HumanTask {
	t.Helper()
	row, err := e.st.Queries.GetOpenHumanTask(e.ctx, sqlc.GetOpenHumanTaskParams{ProjectID: projectID, Kind: string(kind)})
	require.NoError(t, err)
	return store.HumanTaskFromRow(row)
}

func createProject(t *testing.T, svc *projects.Service, ctx context.Context, owner, name string, autonomy domain.AutonomyLevel) domain.Project {
	t.Helper()
	p, err := svc.Create(ctx, owner, uuid.NewString(), projects.CreateInput{
		Name:        name,
		Description: "An integration test project.",
		Prompt:      "Build the requested feature.",
		Autonomy:    autonomy,
	})
	require.NoError(t, err)
	return p
}

func TestFullAutonomyPipelineCompletes(t *testing.T) {
	env, svc, _ := setupEnv(t)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = env.st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})
	p := createProject(t, svc, env.ctx, owner, "full-"+uuid.NewString()[:8], domain.AutonomyFull)

	for stage := 1; stage <= 5; stage++ {
		require.NoError(t, env.engine.RunStage(env.ctx, stage, p.ID), "stage %d", stage)
	}
	got := env.project(t, p.ID)
	assert.Equal(t, domain.ProjectCompleted, got.Status)
	require.NotNil(t, got.ArtifactURL)
	assert.NotEmpty(t, *got.ArtifactURL)
	_, err := os.Stat(filepath.Join(env.data, "artifacts", p.ID.String()+".zip"))
	require.NoError(t, err)

	goalsList := listGoals(t, env, p.ID)
	require.Len(t, goalsList, 1)
	assert.Equal(t, domain.GoalMerged, goalsList[0].Status)
	assert.Equal(t, 0, goalsList[0].Attempts)

	_, err = os.Stat(filepath.Join(env.data, "repos", p.ID.String(), "feature.txt"))
	require.NoError(t, err)
	assert.NotEmpty(t, env.queue.stages)
}

func TestGatedPipelineWaitsForEveryGate(t *testing.T) {
	env, svc, tasks := setupEnv(t)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = env.st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})
	p := createProject(t, svc, env.ctx, owner, "gated-"+uuid.NewString()[:8], domain.AutonomyGated)

	require.NoError(t, env.engine.RunStage(env.ctx, 1, p.ID))
	got := env.project(t, p.ID)
	assert.Equal(t, domain.ProjectAwaitingHuman, got.Status)
	assert.Equal(t, 2, got.Stage)
	planTask := env.openTask(t, p.ID, domain.TaskPlanApproval)

	_, err := tasks.Resolve(env.ctx, owner, planTask.ID, "approve", "lgtm")
	require.NoError(t, err)
	require.NoError(t, env.engine.RunStage(env.ctx, 2, p.ID))
	got = env.project(t, p.ID)
	assert.Equal(t, domain.ProjectAwaitingHuman, got.Status)
	assert.Equal(t, 3, got.Stage)
	testTask := env.openTask(t, p.ID, domain.TaskTestReview)

	_, err = tasks.Resolve(env.ctx, owner, testTask.ID, "approve", "")
	require.NoError(t, err)
	require.NoError(t, env.engine.RunStage(env.ctx, 3, p.ID))
	require.NoError(t, env.engine.RunStage(env.ctx, 4, p.ID))
	got = env.project(t, p.ID)
	assert.Equal(t, domain.ProjectAwaitingHuman, got.Status)
	finalTask := env.openTask(t, p.ID, domain.TaskFinalReview)

	_, err = tasks.Resolve(env.ctx, owner, finalTask.ID, "approve", "")
	require.NoError(t, err)
	require.NoError(t, env.engine.RunStage(env.ctx, 5, p.ID))
	got = env.project(t, p.ID)
	assert.Equal(t, domain.ProjectCompleted, got.Status)
}

func TestCancelDuringStageTwoLeavesNoGateTask(t *testing.T) {
	var cancel func()
	sb := &sandbox.Fake{Handler: func(sandbox.Spec) sandbox.Result {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		return sandbox.Result{ExitCode: 1, Output: "baseline fails"}
	}}
	env, svc, tasks := setupEnvWith(t, sb)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = env.st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})
	p := createProject(t, svc, env.ctx, owner, "cancel-"+uuid.NewString()[:8], domain.AutonomyGated)

	require.NoError(t, env.engine.RunStage(env.ctx, 1, p.ID))
	planTask := env.openTask(t, p.ID, domain.TaskPlanApproval)
	_, err := tasks.Resolve(env.ctx, owner, planTask.ID, "approve", "lgtm")
	require.NoError(t, err)

	// Simulate a cancel that lands while stage 2 is already running.
	cancel = func() {
		_, err := svc.Cancel(env.ctx, owner, p.ID)
		require.NoError(t, err)
	}
	require.NoError(t, env.engine.RunStage(env.ctx, 2, p.ID))

	got := env.project(t, p.ID)
	assert.Equal(t, domain.ProjectCancelled, got.Status)
	_, err = env.st.Queries.GetOpenHumanTask(env.ctx, sqlc.GetOpenHumanTaskParams{
		ProjectID: p.ID,
		Kind:      string(domain.TaskTestReview),
	})
	assert.ErrorIs(t, err, pgx.ErrNoRows)
}

func TestBlockedGoalCanBeRetried(t *testing.T) {
	failing := &sandbox.Fake{Handler: func(sandbox.Spec) sandbox.Result {
		return sandbox.Result{ExitCode: 1, Output: "always failing"}
	}}
	env, svc, _ := setupEnvWith(t, failing)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = env.st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})
	p := createProject(t, svc, env.ctx, owner, "blocked-"+uuid.NewString()[:8], domain.AutonomyFull)

	require.NoError(t, env.engine.RunStage(env.ctx, 1, p.ID))
	require.NoError(t, env.engine.RunStage(env.ctx, 2, p.ID))
	require.NoError(t, env.engine.RunStage(env.ctx, 3, p.ID))

	got := env.project(t, p.ID)
	assert.Equal(t, domain.ProjectAwaitingHuman, got.Status)
	env.openTask(t, p.ID, domain.TaskBlockedGoal)
	list := listGoals(t, env, p.ID)
	require.Len(t, list, 1)
	assert.Equal(t, domain.GoalBlocked, list[0].Status)
	assert.Equal(t, 2, list[0].Attempts)

	goalSvc := goals.New(env.st, env.queue)
	updated, err := goalSvc.Retry(env.ctx, owner, list[0].ID, "try a different approach", 2)
	require.NoError(t, err)
	assert.Equal(t, domain.GoalReady, updated.Status)
	assert.Equal(t, 2, updated.ExtraAttempts)
	assert.Equal(t, "try a different approach", updated.Guidance)

	got = env.project(t, p.ID)
	assert.Equal(t, domain.ProjectOngoing, got.Status)
	_, err = env.st.Queries.GetOpenHumanTask(env.ctx, sqlc.GetOpenHumanTaskParams{ProjectID: p.ID, Kind: string(domain.TaskBlockedGoal)})
	require.Error(t, err)
}

func TestBlockedTesterRetriesStageTwo(t *testing.T) {
	client := &llm.Fake{Handler: func(req llm.Request) (string, error) {
		if strings.Contains(req.System, "TASK:plan") {
			return `{"goals":[{"title":"Implement the requested feature","prompt":"Implement it.","acceptance_criteria":["works"],"depends_on":[],"expected_files":[]}]}`, nil
		}
		return "this is not valid json", nil
	}}
	okSandbox := &sandbox.Fake{Handler: func(sandbox.Spec) sandbox.Result {
		return sandbox.Result{ExitCode: 1, Output: "baseline should fail"}
	}}
	env, svc, tasks := setupEnvFull(t, okSandbox, client)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = env.st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})
	p := createProject(t, svc, env.ctx, owner, "tester-"+uuid.NewString()[:8], domain.AutonomyFull)

	require.NoError(t, env.engine.RunStage(env.ctx, 1, p.ID))
	require.NoError(t, env.engine.RunStage(env.ctx, 2, p.ID))
	got := env.project(t, p.ID)
	assert.Equal(t, domain.ProjectAwaitingHuman, got.Status)
	assert.Equal(t, 2, got.Stage)
	task := env.openTask(t, p.ID, domain.TaskBlockedGoal)

	_, err := tasks.Resolve(env.ctx, owner, task.ID, "retry", "")
	require.NoError(t, err)
	got = env.project(t, p.ID)
	assert.Equal(t, domain.ProjectOngoing, got.Status)
	assert.Equal(t, 2, got.Stage)
	require.NotEmpty(t, env.queue.stages)
	assert.Equal(t, 2, env.queue.stages[len(env.queue.stages)-1])
}

func TestSkippedBlockedGoalFailsProject(t *testing.T) {
	failing := &sandbox.Fake{Handler: func(sandbox.Spec) sandbox.Result {
		return sandbox.Result{ExitCode: 1, Output: "always failing"}
	}}
	env, svc, tasks := setupEnvWith(t, failing)
	owner := "it-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = env.st.Pool.Exec(context.Background(), "DELETE FROM projects WHERE owner_id = $1", owner)
	})
	p := createProject(t, svc, env.ctx, owner, "skip-"+uuid.NewString()[:8], domain.AutonomyFull)

	require.NoError(t, env.engine.RunStage(env.ctx, 1, p.ID))
	require.NoError(t, env.engine.RunStage(env.ctx, 2, p.ID))
	require.NoError(t, env.engine.RunStage(env.ctx, 3, p.ID))
	task := env.openTask(t, p.ID, domain.TaskBlockedGoal)
	_, err := tasks.Resolve(env.ctx, owner, task.ID, "skip", "")
	require.NoError(t, err)

	require.NoError(t, env.engine.RunStage(env.ctx, 3, p.ID))
	require.NoError(t, env.engine.RunStage(env.ctx, 4, p.ID))
	got := env.project(t, p.ID)
	assert.Equal(t, domain.ProjectError, got.Status)
}

func listGoals(t *testing.T, env *env, projectID uuid.UUID) []domain.Goal {
	t.Helper()
	rows, err := env.st.Queries.ListGoalsForProject(env.ctx, projectID)
	require.NoError(t, err)
	out := make([]domain.Goal, len(rows))
	for i, row := range rows {
		out[i] = store.GoalFromRow(row)
	}
	return out
}
