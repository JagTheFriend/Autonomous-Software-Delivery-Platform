// Package domain holds the core types and status rules for ASDP.
package domain

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
)

type AutonomyLevel string

const (
	AutonomyFull  AutonomyLevel = "full"
	AutonomyGated AutonomyLevel = "gated"
	AutonomyStep  AutonomyLevel = "step"
)

type ProjectStatus string

const (
	ProjectStarting      ProjectStatus = "Starting"
	ProjectPlanning      ProjectStatus = "Planning"
	ProjectAwaitingHuman ProjectStatus = "AwaitingHuman"
	ProjectOngoing       ProjectStatus = "Ongoing"
	ProjectIntegrating   ProjectStatus = "Integrating"
	ProjectPackaging     ProjectStatus = "Packaging"
	ProjectCompleted     ProjectStatus = "Completed"
	ProjectPaused        ProjectStatus = "Paused"
	ProjectError         ProjectStatus = "Error"
	ProjectCancelled     ProjectStatus = "Cancelled"
)

type GoalStatus string

const (
	GoalPending    GoalStatus = "Pending"
	GoalReady      GoalStatus = "Ready"
	GoalInProgress GoalStatus = "InProgress"
	GoalTesting    GoalStatus = "Testing"
	GoalPassed     GoalStatus = "Passed"
	GoalMerged     GoalStatus = "Merged"
	GoalBlocked    GoalStatus = "Blocked"
	GoalFailed     GoalStatus = "Failed"
)

type ActorType string

const (
	ActorSystem ActorType = "system"
	ActorBot    ActorType = "bot"
	ActorHuman  ActorType = "human"
)

type HumanTaskKind string

const (
	TaskPlanApproval  HumanTaskKind = "PlanApproval"
	TaskGoalApproval  HumanTaskKind = "GoalApproval"
	TaskTestReview    HumanTaskKind = "TestReview"
	TaskBlockedGoal   HumanTaskKind = "BlockedGoal"
	TaskMergeConflict HumanTaskKind = "MergeConflict"
	TaskFinalReview   HumanTaskKind = "FinalReview"
)

type HumanTaskStatus string

const (
	TaskOpen      HumanTaskStatus = "open"
	TaskResolved  HumanTaskStatus = "resolved"
	TaskExpired   HumanTaskStatus = "expired"
	TaskCancelled HumanTaskStatus = "cancelled"
)

type TestStatus string

const (
	TestPassed TestStatus = "passed"
	TestFailed TestStatus = "failed"
	TestError  TestStatus = "error"
)

type BotRole string

const (
	BotPlanner       BotRole = "planner"
	BotTester        BotRole = "tester"
	BotWorker        BotRole = "worker"
	BotMergeResolver BotRole = "merge_resolver"
)

type BotStatus string

const (
	BotActive BotStatus = "active"
	BotDone   BotStatus = "done"
	BotFailed BotStatus = "failed"
)

// Event types emitted by the orchestrator.
const (
	EventProjectCreated    = "project.created"
	EventProjectPlanned    = "project.planned"
	EventProjectCompleted  = "project.completed"
	EventProjectFailed     = "project.failed"
	EventProjectPaused     = "project.paused"
	EventProjectResumed    = "project.resumed"
	EventProjectCancelled  = "project.cancelled"
	EventStageCompleted    = "stage.completed"
	EventGoalStarted       = "goal.started"
	EventGoalTestsWritten  = "goal.tests_written"
	EventGoalPassed        = "goal.passed"
	EventGoalBlocked       = "goal.blocked"
	EventGoalMerged        = "goal.merged"
	EventGoalFailed        = "goal.failed"
	EventGoalRetried       = "goal.retried"
	EventHumanTaskCreated  = "human_task.created"
	EventHumanTaskResolved = "human_task.resolved"
	EventHumanTaskExpired  = "human_task.expired"
	EventPlanRejected      = "plan.rejected"
	EventMergeConflict     = "merge.conflict"
	EventPullRequestOpened = "pull_request.opened"
	EventArtifactUploaded  = "artifact.uploaded"
)

type Limits struct {
	MaxTimeSeconds     int64
	MaxCostMicros      int64
	MaxAttemptsPerGoal int
}

type Project struct {
	ID                 uuid.UUID
	OwnerID            string
	Name               string
	Description        string
	Prompt             string
	Autonomy           AutonomyLevel
	Status             ProjectStatus
	Stage              int
	MaxTimeSeconds     int64
	MaxCostMicros      int64
	MaxAttemptsPerGoal int
	CostMicros         int64
	IdempotencyKey     string
	RequestHash        string
	PausedFromStatus   *ProjectStatus
	StartedAt          *time.Time
	CompletedAt        *time.Time
	PausedAt           *time.Time
	PausedSeconds      int64
	PRURL              *string
	ArtifactURL        *string
	LastError          *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type Goal struct {
	ID                 uuid.UUID
	ProjectID          uuid.UUID
	Title              string
	Prompt             string
	AcceptanceCriteria []string
	DependsOn          []uuid.UUID
	ExpectedFiles      []string
	Status             GoalStatus
	Attempts           int
	ExtraAttempts      int
	Guidance           string
	BranchName         string
	WorktreePath       string
	LastError          *string
	Position           int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type EventRecord struct {
	ID        int64
	ProjectID uuid.UUID
	GoalID    *uuid.UUID
	ActorType ActorType
	ActorID   string
	Type      string
	Payload   []byte
	CreatedAt time.Time
}

type HumanTask struct {
	ID         uuid.UUID
	ProjectID  uuid.UUID
	GoalID     *uuid.UUID
	Kind       HumanTaskKind
	Status     HumanTaskStatus
	Context    map[string]any
	Options    []string
	ExpiresAt  time.Time
	OnExpire   string
	ResolvedBy *string
	Decision   *string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type TestCase struct {
	ID                  uuid.UUID
	GoalID              uuid.UUID
	Name                string
	FilePath            string
	AcceptanceCriterion string
	CreatedAt           time.Time
}

type TestRun struct {
	ID         uuid.UUID
	GoalID     uuid.UUID
	TestCaseID *uuid.UUID
	Status     TestStatus
	ExitCode   *int32
	Output     string
	DurationMs int64
	CreatedAt  time.Time
}

type Repository struct {
	ID            uuid.UUID
	ProjectID     uuid.UUID
	Provider      string
	URL           string
	DefaultBranch string
	CredentialRef *string
}

type Event struct {
	ProjectID uuid.UUID
	GoalID    *uuid.UUID
	ActorType ActorType
	ActorID   string
	Type      string
	Payload   []byte
}

// ErrInvalidTransition is matched with errors.Is by callers mapping it to 409.
var ErrInvalidTransition = errors.New("invalid transition")

type InvalidTransitionError struct {
	Entity string
	From   string
	To     string
}

func (e *InvalidTransitionError) Error() string {
	return fmt.Sprintf("%s cannot transition from %s to %s", e.Entity, e.From, e.To)
}

func (e *InvalidTransitionError) Is(target error) bool {
	return target == ErrInvalidTransition
}

func CanTransitionProject(from, to ProjectStatus) bool {
	return allowed(projectTransitions[from], to)
}

func CanTransitionGoal(from, to GoalStatus) bool {
	return allowed(goalTransitions[from], to)
}

func (p Project) TimeUsedSeconds(now time.Time) int64 {
	if p.StartedAt == nil {
		return 0
	}
	end := now
	if p.CompletedAt != nil {
		end = *p.CompletedAt
	}
	if end.Before(*p.StartedAt) {
		return 0
	}
	used := int64(end.Sub(*p.StartedAt).Seconds()) - p.PausedSeconds
	if p.PausedAt != nil && p.Status == ProjectPaused {
		used -= int64(now.Sub(*p.PausedAt).Seconds())
	}
	if used < 0 {
		return 0
	}
	return used
}

// BudgetExceeded reports whether the wall-clock or cost budget is spent.
func (p Project) BudgetExceeded(now time.Time) (bool, string) {
	if p.MaxTimeSeconds > 0 && p.TimeUsedSeconds(now) >= p.MaxTimeSeconds {
		return true, "time budget exceeded"
	}
	if p.MaxCostMicros > 0 && p.CostMicros >= p.MaxCostMicros {
		return true, "cost budget exceeded"
	}
	return false, ""
}

func IsProjectTerminal(s ProjectStatus) bool {
	return s == ProjectCompleted || s == ProjectError || s == ProjectCancelled
}

func IsGoalTerminal(s GoalStatus) bool {
	return s == GoalMerged || s == GoalFailed
}

// ErrUnsafePath is returned for repository-relative paths that could escape
// the worktree or target git internals.
var ErrUnsafePath = errors.New("unsafe repository path")

// SafeRelPath validates a path supplied by an LLM before it is written to a
// worktree.
func SafeRelPath(p string) error {
	if p == "" || len(p) > 300 {
		return ErrUnsafePath
	}
	if strings.ContainsAny(p, "\x00\r\n") {
		return ErrUnsafePath
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return ErrUnsafePath
	}
	if path.Clean(p) != p {
		return ErrUnsafePath
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return ErrUnsafePath
		}
	}
	if strings.HasPrefix(p, ".git/") || p == ".git" {
		return ErrUnsafePath
	}
	return nil
}

func allowed[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

var projectTransitions = map[ProjectStatus][]ProjectStatus{
	ProjectStarting: {ProjectPlanning, ProjectPaused, ProjectCancelled, ProjectError},
	ProjectPlanning: {ProjectAwaitingHuman, ProjectOngoing, ProjectPaused, ProjectCancelled, ProjectError},
	ProjectAwaitingHuman: {
		ProjectPlanning, ProjectOngoing, ProjectPackaging, ProjectPaused, ProjectCancelled, ProjectError,
	},
	ProjectOngoing: {
		ProjectAwaitingHuman, ProjectIntegrating, ProjectPackaging, ProjectPaused, ProjectCancelled, ProjectError,
	},
	ProjectIntegrating: {
		ProjectAwaitingHuman, ProjectPackaging, ProjectPaused, ProjectCancelled, ProjectError,
	},
	ProjectPackaging: {ProjectCompleted, ProjectPaused, ProjectCancelled, ProjectError},
	ProjectPaused: {
		ProjectStarting, ProjectPlanning, ProjectAwaitingHuman, ProjectOngoing,
		ProjectIntegrating, ProjectPackaging, ProjectCancelled, ProjectError,
	},
	ProjectCompleted: {},
	ProjectError:     {},
	ProjectCancelled: {},
}

var goalTransitions = map[GoalStatus][]GoalStatus{
	GoalPending:    {GoalReady, GoalBlocked, GoalFailed},
	GoalReady:      {GoalInProgress, GoalBlocked, GoalFailed},
	GoalInProgress: {GoalTesting, GoalBlocked, GoalFailed},
	GoalTesting:    {GoalPassed, GoalInProgress, GoalBlocked, GoalFailed},
	GoalPassed:     {GoalMerged, GoalBlocked, GoalFailed},
	GoalBlocked:    {GoalReady, GoalFailed},
	GoalMerged:     {},
	GoalFailed:     {},
}
