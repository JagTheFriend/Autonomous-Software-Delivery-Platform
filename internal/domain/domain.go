// Package domain holds the core types and status rules for ASDP.
package domain

import (
	"errors"
	"fmt"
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
	PRURL              *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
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
	return int64(end.Sub(*p.StartedAt).Seconds())
}

func IsProjectTerminal(s ProjectStatus) bool {
	return s == ProjectCompleted || s == ProjectError || s == ProjectCancelled
}

func IsGoalTerminal(s GoalStatus) bool {
	return s == GoalMerged || s == GoalFailed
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
	GoalTesting:    {GoalPassed, GoalBlocked, GoalFailed},
	GoalPassed:     {GoalMerged, GoalBlocked, GoalFailed},
	GoalBlocked:    {GoalReady, GoalFailed},
	GoalMerged:     {},
	GoalFailed:     {},
}
