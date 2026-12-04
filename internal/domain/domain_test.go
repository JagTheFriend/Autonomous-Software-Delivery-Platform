package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		from ProjectStatus
		to   ProjectStatus
		want bool
	}{
		{"start to planning", ProjectStarting, ProjectPlanning, true},
		{"start to paused", ProjectStarting, ProjectPaused, true},
		{"start to completed", ProjectStarting, ProjectCompleted, false},
		{"planning to gate", ProjectPlanning, ProjectAwaitingHuman, true},
		{"gate to ongoing", ProjectAwaitingHuman, ProjectOngoing, true},
		{"gate to packaging", ProjectAwaitingHuman, ProjectPackaging, true},
		{"ongoing to integrating", ProjectOngoing, ProjectIntegrating, true},
		{"integrating to packaging", ProjectIntegrating, ProjectPackaging, true},
		{"packaging to completed", ProjectPackaging, ProjectCompleted, true},
		{"paused to ongoing", ProjectPaused, ProjectOngoing, true},
		{"completed is terminal", ProjectCompleted, ProjectOngoing, false},
		{"error is terminal", ProjectError, ProjectPlanning, false},
		{"cancelled is terminal", ProjectCancelled, ProjectStarting, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, CanTransitionProject(tc.from, tc.to))
		})
	}
}

func TestGoalTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		from GoalStatus
		to   GoalStatus
		want bool
	}{
		{GoalPending, GoalReady, true},
		{GoalReady, GoalInProgress, true},
		{GoalInProgress, GoalTesting, true},
		{GoalTesting, GoalPassed, true},
		{GoalPassed, GoalMerged, true},
		{GoalBlocked, GoalReady, true},
		{GoalMerged, GoalReady, false},
		{GoalFailed, GoalReady, false},
	}
	for _, tc := range tests {
		t.Run(string(tc.from)+"->"+string(tc.to), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, CanTransitionGoal(tc.from, tc.to))
		})
	}
}

func TestInvalidTransitionErrorIs(t *testing.T) {
	t.Parallel()
	err := &InvalidTransitionError{Entity: "project", From: "Completed", To: "Ongoing"}
	require.True(t, errors.Is(err, ErrInvalidTransition))
}

func TestTimeUsedSeconds(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(90 * time.Second)

	assert.Equal(t, int64(0), (Project{}).TimeUsedSeconds(now))
	assert.Equal(t, int64(90), (Project{StartedAt: &start}).TimeUsedSeconds(now))

	done := start.Add(30 * time.Second)
	assert.Equal(t, int64(30), (Project{StartedAt: &start, CompletedAt: &done}).TimeUsedSeconds(now))
}
