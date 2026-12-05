package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitCommitBranchAndWorktree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	client := New()

	require.NoError(t, client.Init(ctx, repo))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644))
	require.NoError(t, client.CommitAll(ctx, repo, "init"))

	worktree := filepath.Join(root, "wt")
	require.NoError(t, client.AddWorktree(ctx, repo, worktree, "feature"))
	_, err := os.Stat(filepath.Join(worktree, "README.md"))
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(filepath.Join(worktree, "feature.txt"), []byte("x"), 0o644))
	require.NoError(t, client.CommitAll(ctx, worktree, "feature"))
	_, err = client.Merge(ctx, repo, "feature", "merge feature")
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(repo, "feature.txt"))
	require.NoError(t, err)
}

func TestAddWorktreeIsIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	client := New()
	require.NoError(t, client.Init(ctx, repo))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o644))
	require.NoError(t, client.CommitAll(ctx, repo, "init"))

	worktree := filepath.Join(root, "wt")
	require.NoError(t, client.AddWorktree(ctx, repo, worktree, "branch"))
	require.NoError(t, client.AddWorktree(ctx, repo, worktree, "branch"))
	assert.False(t, client.HasRemote(ctx, repo))
}

func TestResetHardDiscardsChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	client := New()
	require.NoError(t, client.Init(ctx, repo))
	path := filepath.Join(repo, "a.txt")
	require.NoError(t, os.WriteFile(path, []byte("one"), 0o644))
	require.NoError(t, client.CommitAll(ctx, repo, "one"))
	require.NoError(t, os.WriteFile(path, []byte("two"), 0o644))
	require.NoError(t, client.ResetHard(ctx, repo, "main"))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "one", string(raw))
}
