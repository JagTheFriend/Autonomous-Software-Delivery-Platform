// Package git shells out to the git CLI. Worktrees and branches live under
// the configured data directory.
package git

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Client interface {
	Init(ctx context.Context, dir string) error
	Clone(ctx context.Context, url, dir, token string) error
	AddWorktree(ctx context.Context, repoDir, worktree, branch string) error
	CommitAll(ctx context.Context, worktree, message string) error
	Clean(ctx context.Context, dir string) error
	ResetHard(ctx context.Context, dir, ref string) error
	CreateBranch(ctx context.Context, repoDir, name string) error
	Merge(ctx context.Context, repoDir, branch, message string) (string, error)
	AbortMerge(ctx context.Context, repoDir string) error
	ConflictedFiles(ctx context.Context, repoDir string) ([]string, error)
	ResolveConflicts(ctx context.Context, repoDir string) error
	HasRemote(ctx context.Context, repoDir string) bool
	Push(ctx context.Context, repoDir, branch, token string) error
}

type CLI struct {
	bin string
}

func New() *CLI {
	return &CLI{bin: "git"}
}

func (c *CLI) Init(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // sandbox user must read the repo
		return fmt.Errorf("create repo dir: %w", err)
	}
	if _, err := c.run(ctx, dir, "init", "-b", "main"); err != nil {
		return fmt.Errorf("git init: %w", err)
	}
	return nil
}

func (c *CLI) Clone(ctx context.Context, url, dir, token string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil { //nolint:gosec // sandbox user must read the repo
		return fmt.Errorf("create clone parent: %w", err)
	}
	args := []string{"clone", "--quiet"}
	if token != "" {
		header := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		args = append([]string{"-c", "http.extraHeader=Authorization: Basic " + header}, args...)
	}
	args = append(args, url, dir)
	if _, err := c.run(ctx, "", args...); err != nil {
		return fmt.Errorf("git clone: %w", err)
	}
	return nil
}

func (c *CLI) AddWorktree(ctx context.Context, repoDir, worktree, branch string) error {
	if _, err := os.Stat(filepath.Join(worktree, ".git")); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil { //nolint:gosec // sandbox user must read the worktree
		return fmt.Errorf("create worktree parent: %w", err)
	}
	exists, err := c.branchExists(ctx, repoDir, branch)
	if err != nil {
		return err
	}
	if exists {
		if _, err := c.run(ctx, repoDir, "worktree", "add", "--quiet", worktree, branch); err != nil {
			return fmt.Errorf("git worktree add existing branch: %w", err)
		}
		return nil
	}
	if _, err := c.run(ctx, repoDir, "worktree", "add", "--quiet", "-b", branch, worktree, "HEAD"); err != nil {
		return fmt.Errorf("git worktree add: %w", err)
	}
	return nil
}

func (c *CLI) CommitAll(ctx context.Context, worktree, message string) error {
	if _, err := c.run(ctx, worktree, "add", "-A"); err != nil {
		return fmt.Errorf("git add: %w", err)
	}
	status, err := c.run(ctx, worktree, "status", "--porcelain")
	if err != nil {
		return fmt.Errorf("git status: %w", err)
	}
	if strings.TrimSpace(status) == "" {
		return nil
	}
	if _, err := c.run(ctx, worktree,
		"-c", "user.name=ASDP", "-c", "user.email=asdp@localhost",
		"commit", "--quiet", "-m", message,
	); err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	return nil
}

func (c *CLI) Clean(ctx context.Context, dir string) error {
	if _, err := c.run(ctx, dir, "reset", "--hard", "HEAD"); err != nil {
		return fmt.Errorf("git reset: %w", err)
	}
	if _, err := c.run(ctx, dir, "clean", "-fd"); err != nil {
		return fmt.Errorf("git clean: %w", err)
	}
	return nil
}

func (c *CLI) ResetHard(ctx context.Context, dir, ref string) error {
	if _, err := c.run(ctx, dir, "reset", "--hard", ref); err != nil {
		return fmt.Errorf("git reset --hard %s: %w", ref, err)
	}
	return nil
}

func (c *CLI) CreateBranch(ctx context.Context, repoDir, name string) error {
	if _, err := c.run(ctx, repoDir, "checkout", "-B", name); err != nil {
		return fmt.Errorf("git checkout -B %s: %w", name, err)
	}
	return nil
}

func (c *CLI) Merge(ctx context.Context, repoDir, branch, message string) (string, error) {
	out, err := c.run(ctx, repoDir,
		"-c", "user.name=ASDP", "-c", "user.email=asdp@localhost",
		"merge", "--no-ff", branch, "-m", message,
	)
	if err != nil {
		return out, fmt.Errorf("git merge %s: %w", branch, err)
	}
	return out, nil
}

func (c *CLI) AbortMerge(ctx context.Context, repoDir string) error {
	if _, err := c.run(ctx, repoDir, "merge", "--abort"); err != nil {
		return fmt.Errorf("git merge --abort: %w", err)
	}
	return nil
}

func (c *CLI) ConflictedFiles(ctx context.Context, repoDir string) ([]string, error) {
	out, err := c.run(ctx, repoDir, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil, fmt.Errorf("git diff conflicts: %w", err)
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

func (c *CLI) ResolveConflicts(ctx context.Context, repoDir string) error {
	if _, err := c.run(ctx, repoDir, "add", "-A"); err != nil {
		return fmt.Errorf("git add resolved files: %w", err)
	}
	if _, err := c.run(ctx, repoDir,
		"-c", "user.name=ASDP", "-c", "user.email=asdp@localhost",
		"commit", "--quiet", "--no-edit",
	); err != nil {
		return fmt.Errorf("git commit merge: %w", err)
	}
	return nil
}

func (c *CLI) HasRemote(ctx context.Context, repoDir string) bool {
	out, err := c.run(ctx, repoDir, "remote")
	return err == nil && strings.TrimSpace(out) != ""
}

func (c *CLI) Push(ctx context.Context, repoDir, branch, token string) error {
	args := []string{"push", "--quiet", "origin", branch}
	if token != "" {
		header := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		args = append([]string{"-c", "http.extraHeader=Authorization: Basic " + header}, args...)
	}
	if _, err := c.run(ctx, repoDir, args...); err != nil {
		return fmt.Errorf("git push: %w", err)
	}
	return nil
}

func (c *CLI) branchExists(ctx context.Context, repoDir, branch string) (bool, error) {
	_, err := c.run(ctx, repoDir, "rev-parse", "--verify", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return false, nil
	}
	return false, fmt.Errorf("git rev-parse: %w", err)
}

func (c *CLI) run(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, c.bin, args...) //nolint:gosec // bin is fixed to git; args are validated by callers
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
