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

func TestSafeRelPath(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"main.go", "internal/pkg/file.go", "docs/api.md"} {
		require.NoError(t, SafeRelPath(ok), ok)
	}
	for _, bad := range []string{"", "/abs", "../escape", "a/../b", "a//b", ".git/config", "a\\b", "a\nb"} {
		require.ErrorIs(t, SafeRelPath(bad), ErrUnsafePath, bad)
	}
}

func TestBudgetExceeded(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	start := now.Add(-2 * time.Hour)
	p := Project{StartedAt: &start, MaxTimeSeconds: 3600}
	exceeded, reason := p.BudgetExceeded(now)
	assert.True(t, exceeded)
	assert.Contains(t, reason, "time")

	p = Project{StartedAt: &start, MaxCostMicros: 100, CostMicros: 100}
	exceeded, reason = p.BudgetExceeded(now)
	assert.True(t, exceeded)
	assert.Contains(t, reason, "cost")

	p = Project{StartedAt: &start, MaxTimeSeconds: 7300, MaxCostMicros: 100}
	exceeded, _ = p.BudgetExceeded(now)
	assert.False(t, exceeded)
}

func TestGoalTestingCanRetry(t *testing.T) {
	t.Parallel()
	assert.True(t, CanTransitionGoal(GoalTesting, GoalInProgress))
}
