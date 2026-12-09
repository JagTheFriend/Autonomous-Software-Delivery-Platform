package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const maxOutput = 256 << 10

type DockerConfig struct {
	Bin            string
	Image          string
	MemoryMB       int64
	CPUs           float64
	PIDs           int
	UID            int
	GID            int
	DefaultTimeout time.Duration
}

type Docker struct {
	cfg DockerConfig
}

func NewDocker(cfg DockerConfig) *Docker {
	if cfg.Bin == "" {
		cfg.Bin = "docker"
	}
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = 5 * time.Minute
	}
	return &Docker{cfg: cfg}
}

func (d *Docker) Run(ctx context.Context, spec Spec) (Result, error) {
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = d.cfg.DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	name := containerName()
	args := d.args(name, spec)
	cmd := exec.CommandContext(runCtx, d.cfg.Bin, args...) //nolint:gosec // bin is fixed to docker; args are built internally
	started := time.Now()
	out, err := cmd.CombinedOutput()
	duration := time.Since(started)
	output := string(out)
	if len(output) > maxOutput {
		output = output[:maxOutput] + "\n[output truncated]"
	}

	result := Result{Output: output, Duration: duration}
	if runCtx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.ExitCode = -1
		d.remove(name)
		return result, nil
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		return result, fmt.Errorf("run sandbox: %w", err)
	}
	return result, nil
}

func (d *Docker) args(name string, spec Spec) []string {
	args := []string{
		"run", "--rm", "--name", name,
		"--network", "none",
		"--ipc", "none",
		"--memory", strconv.FormatInt(d.cfg.MemoryMB, 10) + "m",
		"--cpus", strconv.FormatFloat(d.cfg.CPUs, 'f', -1, 64),
		"--pids-limit", strconv.Itoa(d.cfg.PIDs),
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--read-only",
		"--tmpfs", "/tmp:rw,nosuid,exec,size=1g",
		"--ulimit", "nofile=1024:1024",
		"--user", strconv.Itoa(d.cfg.UID) + ":" + strconv.Itoa(d.cfg.GID),
		"-v", spec.HostWorktree + ":/workspace:rw",
		"-w", "/workspace",
		"-e", "HOME=/tmp",
		"-e", "GOCACHE=/tmp/go-cache",
		"-e", "GOPATH=/tmp/go",
		"-e", "GOFLAGS=-mod=mod",
		"-e", "CGO_ENABLED=0",
	}
	for k, v := range spec.Env {
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, d.cfg.Image)
	args = append(args, spec.Command...)
	return args
}

func (d *Docker) remove(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, d.cfg.Bin, "rm", "-f", name).Run() //nolint:gosec // fixed docker binary and args
}

func containerName() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "asdp-sandbox-" + hex.EncodeToString(b[:])
}

// DescribeArgs is used by tests and logs without starting a container.
func (d *Docker) DescribeArgs(name string, spec Spec) string {
	return strings.Join(d.args(name, spec), " ")
}
