// Package orchestrator is the deterministic state machine. LLMs only make
// judgment calls through the agents package.
package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/codehost"
	"jagthefriend/ocds/internal/delivery"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/events"
	"jagthefriend/ocds/internal/git"
	"jagthefriend/ocds/internal/sandbox"
	"jagthefriend/ocds/internal/store"
	"jagthefriend/ocds/internal/store/sqlc"
)

var (
	errStop = errors.New("stage stopped")
)

type Enqueuer interface {
	EnqueueStage(ctx context.Context, tx pgx.Tx, stage int, projectID uuid.UUID) error
}

// Metrics receives LLM spend totals.
type Metrics interface {
	AddLLMCost(micros int64)
}

type Config struct {
	DataDir        string
	HostDataDir    string
	MaxWorkers     int
	PlanRetries    int
	TestRegens     int
	MaxGoals       int
	HumanTaskTTL   time.Duration
	AgentTimeout   time.Duration
	SandboxTimeout time.Duration
	GitHubToken    string
	GitHubOwner    string
}

type Engine struct {
	store    *store.Store
	events   events.Writer
	queue    Enqueuer
	planner  *agents.Planner
	tester   *agents.Tester
	worker   *agents.Worker
	resolver *agents.Resolver
	git      git.Client
	sandbox  sandbox.Runner
	codehost codehost.Client
	delivery delivery.Store
	metrics  Metrics
	log      *slog.Logger
	cfg      Config
	now      func() time.Time
}

type Deps struct {
	Store    *store.Store
	Events   events.Writer
	Queue    Enqueuer
	Planner  *agents.Planner
	Tester   *agents.Tester
	Worker   *agents.Worker
	Resolver *agents.Resolver
	Git      git.Client
	Sandbox  sandbox.Runner
	Codehost codehost.Client
	Delivery delivery.Store
	Metrics  Metrics
	Logger   *slog.Logger
	Config   Config
	Now      func() time.Time
}

func New(d Deps) *Engine {
	now := d.Now
	if now == nil {
		now = time.Now
	}
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{
		store:    d.Store,
		events:   d.Events,
		queue:    d.Queue,
		planner:  d.Planner,
		tester:   d.Tester,
		worker:   d.Worker,
		resolver: d.Resolver,
		git:      d.Git,
		sandbox:  d.Sandbox,
		codehost: d.Codehost,
		delivery: d.Delivery,
		metrics:  d.Metrics,
		log:      logger,
		cfg:      d.Config,
		now:      now,
	}
}

func (e *Engine) RunStage(ctx context.Context, stage int, projectID uuid.UUID) error {
	row, err := e.store.Queries.GetProjectByID(ctx, projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load project: %w", err)
	}
	p := store.ProjectFromRow(row)
	if domain.IsProjectTerminal(p.Status) || p.Status == domain.ProjectPaused {
		return nil
	}
	if p.Stage != stage {
		return nil
	}
	if exceeded, reason := p.BudgetExceeded(e.now()); exceeded {
		return e.failProject(ctx, p.ID, reason)
	}

	switch stage {
	case 1:
		err = e.runStage1(ctx, p)
	case 2:
		err = e.runStage2(ctx, p)
	case 3:
		err = e.runStage3(ctx, p)
	case 4:
		err = e.runStage4(ctx, p)
	case 5:
		err = e.runStage5(ctx, p)
	default:
		return fmt.Errorf("unknown stage %d", stage)
	}
	if errors.Is(err, errStop) {
		return nil
	}
	return err
}

// ExpireTasks applies the configured expiry action to overdue human tasks.
// It is safe to run concurrently with workers.
func (e *Engine) ExpireTasks(ctx context.Context) error {
	rows, err := e.store.Queries.ExpireHumanTasks(ctx)
	if err != nil {
		return fmt.Errorf("expire human tasks: %w", err)
	}
	for _, row := range rows {
		task := store.HumanTaskFromRow(row)
		project, err := e.store.Queries.GetProjectByID(ctx, task.ProjectID)
		if err != nil {
			return fmt.Errorf("load project for expired task: %w", err)
		}
		p := store.ProjectFromRow(project)
		switch task.OnExpire {
		case "cancel":
			if err := e.cancelProject(ctx, p.ID, "human task expired"); err != nil {
				return err
			}
		case "fail":
			if err := e.failProject(ctx, p.ID, "human task expired"); err != nil {
				return err
			}
		default:
			if err := e.pauseProject(ctx, p.ID); err != nil {
				return err
			}
		}
		if err := e.writeEvent(ctx, p.ID, task.GoalID, domain.EventHumanTaskExpired, map[string]any{
			"task_id": task.ID,
			"kind":    task.Kind,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) transitionProject(ctx context.Context, id uuid.UUID, from, to domain.ProjectStatus) (bool, error) {
	rows, err := e.store.Queries.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
		ID:         id,
		FromStatus: string(from),
		ToStatus:   string(to),
	})
	if err != nil {
		return false, fmt.Errorf("transition project %s->%s: %w", from, to, err)
	}
	return rows > 0, nil
}

func (e *Engine) transitionGoal(ctx context.Context, id uuid.UUID, from, to domain.GoalStatus) (bool, error) {
	rows, err := e.store.Queries.TransitionGoalStatus(ctx, sqlc.TransitionGoalStatusParams{
		ID:         id,
		FromStatus: string(from),
		ToStatus:   string(to),
	})
	if err != nil {
		return false, fmt.Errorf("transition goal %s->%s: %w", from, to, err)
	}
	return rows > 0, nil
}

func (e *Engine) writeEvent(ctx context.Context, projectID uuid.UUID, goalID *uuid.UUID, typ string, payload map[string]any) error {
	return e.events.Write(ctx, e.store.Queries, domain.Event{
		ProjectID: projectID,
		GoalID:    goalID,
		ActorType: domain.ActorSystem,
		ActorID:   "orchestrator",
		Type:      typ,
		Payload:   marshalPayload(payload),
	})
}

func (e *Engine) writeEventTx(ctx context.Context, q *sqlc.Queries, projectID uuid.UUID, goalID *uuid.UUID, typ string, payload map[string]any) error {
	return e.events.Write(ctx, q, domain.Event{
		ProjectID: projectID,
		GoalID:    goalID,
		ActorType: domain.ActorSystem,
		ActorID:   "orchestrator",
		Type:      typ,
		Payload:   marshalPayload(payload),
	})
}

func marshalPayload(payload map[string]any) []byte {
	if payload == nil {
		return []byte("{}")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return []byte("{}")
	}
	return raw
}

func (e *Engine) failProject(ctx context.Context, id uuid.UUID, reason string) error {
	err := e.store.WithTx(ctx, func(_ pgx.Tx, q *sqlc.Queries) error {
		rows, err := q.FailProject(ctx, sqlc.FailProjectParams{ID: id, LastError: &reason})
		if err != nil {
			return fmt.Errorf("fail project: %w", err)
		}
		if rows == 0 {
			return nil
		}
		if err := q.CancelOpenHumanTasks(ctx, id); err != nil {
			return fmt.Errorf("cancel open tasks: %w", err)
		}
		return e.writeEventTx(ctx, q, id, nil, domain.EventProjectFailed, map[string]any{"reason": reason})
	})
	if err != nil {
		return err
	}
	e.log.Warn("project failed", "project_id", id, "reason", reason)
	return errStop
}

func (e *Engine) cancelProject(ctx context.Context, id uuid.UUID, reason string) error {
	err := e.store.WithTx(ctx, func(_ pgx.Tx, q *sqlc.Queries) error {
		rows, err := q.CancelProjectSystem(ctx, id)
		if err != nil {
			return fmt.Errorf("cancel project: %w", err)
		}
		if rows == 0 {
			return nil
		}
		if err := q.CancelOpenHumanTasks(ctx, id); err != nil {
			return fmt.Errorf("cancel open tasks: %w", err)
		}
		return e.writeEventTx(ctx, q, id, nil, domain.EventProjectCancelled, map[string]any{"reason": reason})
	})
	if err != nil {
		return err
	}
	return errStop
}

func (e *Engine) pauseProject(ctx context.Context, id uuid.UUID) error {
	err := e.store.WithTx(ctx, func(_ pgx.Tx, q *sqlc.Queries) error {
		rows, err := q.PauseProjectSystem(ctx, id)
		if err != nil {
			return fmt.Errorf("pause project: %w", err)
		}
		if rows == 0 {
			return nil
		}
		return e.writeEventTx(ctx, q, id, nil, domain.EventProjectPaused, map[string]any{"reason": "expired human task"})
	})
	if err != nil {
		return err
	}
	return errStop
}

func (e *Engine) addUsage(ctx context.Context, p domain.Project, costMicros int64) error {
	if costMicros <= 0 {
		return nil
	}
	if e.metrics != nil {
		e.metrics.AddLLMCost(costMicros)
	}
	total, err := e.store.Queries.AddProjectCost(ctx, sqlc.AddProjectCostParams{ID: p.ID, CostMicros: costMicros})
	if err != nil {
		return fmt.Errorf("add project cost: %w", err)
	}
	if p.MaxCostMicros > 0 && total > p.MaxCostMicros {
		return e.failProject(ctx, p.ID, "cost budget exceeded")
	}
	return nil
}

func (e *Engine) repoDir(projectID uuid.UUID) string {
	return filepath.Join(e.cfg.DataDir, "repos", projectID.String())
}

func (e *Engine) worktreeDir(projectID, goalID uuid.UUID) string {
	return filepath.Join(e.cfg.DataDir, "worktrees", projectID.String(), goalID.String())
}

// hostPath maps a path inside the app container to the path visible to the
// Docker daemon when it starts a sibling container.
func (e *Engine) hostPath(path string) string {
	rel, err := filepath.Rel(e.cfg.DataDir, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return path
	}
	return filepath.Join(e.cfg.HostDataDir, rel)
}

func (e *Engine) ensureWorktree(ctx context.Context, p domain.Project, g domain.Goal) (domain.Goal, error) {
	repoDir := e.repoDir(p.ID)
	branch := g.BranchName
	if branch == "" {
		branch = "asdp/goal-" + shortID(g.ID)
	}
	worktree := g.WorktreePath
	if worktree == "" {
		worktree = e.worktreeDir(p.ID, g.ID)
	}
	if err := e.git.AddWorktree(ctx, repoDir, worktree, branch); err != nil {
		return g, err
	}
	if g.BranchName != branch || g.WorktreePath != worktree {
		if err := e.store.Queries.SetGoalWorkspace(ctx, sqlc.SetGoalWorkspaceParams{
			ID:           g.ID,
			BranchName:   branch,
			WorktreePath: worktree,
		}); err != nil {
			return g, fmt.Errorf("store goal workspace: %w", err)
		}
		g.BranchName = branch
		g.WorktreePath = worktree
	}
	return g, nil
}

func shortID(id uuid.UUID) string {
	return strings.ReplaceAll(id.String(), "-", "")[:8]
}

func (e *Engine) createTask(ctx context.Context, q *sqlc.Queries, p domain.Project, kind domain.HumanTaskKind, goalID *uuid.UUID, payload map[string]any, options []string, onExpire string) (*sqlc.HumanTask, error) {
	if goalID != nil {
		if _, err := q.GetOpenHumanTaskForGoal(ctx, sqlc.GetOpenHumanTaskForGoalParams{
			ProjectID: p.ID,
			GoalID:    goalID,
			Kind:      string(kind),
		}); err == nil {
			return nil, nil
		}
	} else if _, err := q.GetOpenHumanTask(ctx, sqlc.GetOpenHumanTaskParams{ProjectID: p.ID, Kind: string(kind)}); err == nil {
		return nil, nil
	}
	contextJSON := marshalPayload(payload)
	optionsJSON, err := json.Marshal(options)
	if err != nil {
		return nil, fmt.Errorf("marshal task options: %w", err)
	}
	if onExpire == "" {
		onExpire = "pause"
	}
	task, err := q.CreateHumanTask(ctx, sqlc.CreateHumanTaskParams{
		ProjectID: p.ID,
		GoalID:    goalID,
		Kind:      string(kind),
		Context:   contextJSON,
		Options:   optionsJSON,
		ExpiresAt: e.now().Add(e.cfg.HumanTaskTTL),
		OnExpire:  onExpire,
	})
	if err != nil {
		return nil, fmt.Errorf("create human task: %w", err)
	}
	if err := e.writeEventTx(ctx, q, p.ID, goalID, domain.EventHumanTaskCreated, map[string]any{
		"task_id": task.ID,
		"kind":    kind,
	}); err != nil {
		return nil, err
	}
	return &task, nil
}

func (e *Engine) requireGate(autonomy domain.AutonomyLevel) bool {
	return autonomy == domain.AutonomyGated || autonomy == domain.AutonomyStep
}

func (e *Engine) stopForGate(ctx context.Context, p domain.Project, kind domain.HumanTaskKind, goalID *uuid.UUID, payload map[string]any, options []string) error {
	err := e.store.WithTx(ctx, func(_ pgx.Tx, q *sqlc.Queries) error {
		ok, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
			ID:         p.ID,
			FromStatus: string(p.Status),
			ToStatus:   string(domain.ProjectAwaitingHuman),
		})
		if err != nil {
			return fmt.Errorf("transition project to awaiting human: %w", err)
		}
		if ok == 0 {
			return nil
		}
		_, err = e.createTask(ctx, q, p, kind, goalID, payload, options, "pause")
		return err
	})
	if err != nil {
		return err
	}
	return errStop
}

func (e *Engine) goalBlocked(ctx context.Context, p domain.Project, g domain.Goal, reason string) error {
	err := e.store.WithTx(ctx, func(_ pgx.Tx, q *sqlc.Queries) error {
		if _, err := q.TransitionGoalStatus(ctx, sqlc.TransitionGoalStatusParams{
			ID:         g.ID,
			FromStatus: string(g.Status),
			ToStatus:   string(domain.GoalBlocked),
		}); err != nil {
			return fmt.Errorf("block goal: %w", err)
		}
		reasonCopy := reason
		if err := q.SetGoalLastError(ctx, sqlc.SetGoalLastErrorParams{ID: g.ID, LastError: &reasonCopy}); err != nil {
			return fmt.Errorf("store goal error: %w", err)
		}
		if p.Status != domain.ProjectAwaitingHuman {
			if _, err := q.TransitionProjectStatus(ctx, sqlc.TransitionProjectStatusParams{
				ID:         p.ID,
				FromStatus: string(p.Status),
				ToStatus:   string(domain.ProjectAwaitingHuman),
			}); err != nil {
				return fmt.Errorf("pause project for blocked goal: %w", err)
			}
		}
		if _, err := e.createTask(ctx, q, p, domain.TaskBlockedGoal, &g.ID, map[string]any{
			"reason":     reason,
			"goal":       g.Title,
			"attempts":   g.Attempts,
			"last_error": reason,
		}, []string{"retry", "skip", "cancel"}, "fail"); err != nil {
			return err
		}
		return e.writeEventTx(ctx, q, p.ID, &g.ID, domain.EventGoalBlocked, map[string]any{"reason": reason})
	})
	if err != nil {
		return err
	}
	return errStop
}

func (e *Engine) ensureDir(path string) error {
	if err := os.MkdirAll(path, 0o755); err != nil { //nolint:gosec // sandbox user must read the worktree
		return fmt.Errorf("create directory %s: %w", path, err)
	}
	return nil
}

func (e *Engine) runSandbox(ctx context.Context, worktree string, command []string) (sandbox.Result, error) {
	timeout := e.cfg.SandboxTimeout
	if timeout <= 0 {
		timeout = e.cfg.AgentTimeout
	}
	return e.sandbox.Run(ctx, sandbox.Spec{
		HostWorktree: e.hostPath(worktree),
		Command:      command,
		Timeout:      timeout,
	})
}

func (e *Engine) recordTestRun(ctx context.Context, goalID uuid.UUID, result sandbox.Result, testCaseID *uuid.UUID) error {
	status := domain.TestError
	switch {
	case result.TimedOut:
		status = domain.TestError
	case result.ExitCode == 0:
		status = domain.TestPassed
	case result.ExitCode == 1:
		status = domain.TestFailed
	}
	output := result.Output
	if len(output) > 16<<10 {
		output = output[:16<<10] + "\n[truncated]"
	}
	exitCode := int32(max(math.MinInt32, min(math.MaxInt32, result.ExitCode)))
	_, err := e.store.Queries.CreateTestRun(ctx, sqlc.CreateTestRunParams{
		GoalID:     goalID,
		TestCaseID: testCaseID,
		Status:     string(status),
		ExitCode:   &exitCode,
		Output:     &output,
		DurationMs: result.Duration.Milliseconds(),
	})
	if err != nil {
		return fmt.Errorf("record test run: %w", err)
	}
	return nil
}
