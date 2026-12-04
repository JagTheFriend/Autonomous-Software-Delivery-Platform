// Package orchestrator is the deterministic state machine. Stage work is added
// milestone by milestone; M1 only wires the job entry point.
package orchestrator

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

type Orchestrator struct {
	logger *slog.Logger
}

func New(logger *slog.Logger) *Orchestrator {
	return &Orchestrator{logger: logger}
}

// RunStage1 is the resume-safe entry point for Stage 1. TODO(M2): planner,
// PlanChecker, repo/worktrees, Gate 1.
func (o *Orchestrator) RunStage1(_ context.Context, projectID uuid.UUID) error {
	o.logger.Info("stage1 job received; planner not implemented yet", "project_id", projectID)
	return nil
}
