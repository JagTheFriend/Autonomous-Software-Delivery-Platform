// Package sandbox runs untrusted build and test commands in a hardened
// container.
package sandbox

import (
	"context"
	"time"
)

type Spec struct {
	// HostWorktree is the absolute host path bind-mounted at /workspace.
	HostWorktree string
	Command      []string
	Env          map[string]string
	Timeout      time.Duration
}

type Result struct {
	ExitCode int
	Output   string
	TimedOut bool
	Duration time.Duration
}

func (r Result) Passed() bool {
	return r.ExitCode == 0 && !r.TimedOut
}

type Runner interface {
	Run(ctx context.Context, spec Spec) (Result, error)
}
