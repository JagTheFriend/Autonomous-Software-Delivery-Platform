package sandbox

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDockerArgsAreHardened(t *testing.T) {
	t.Parallel()
	d := NewDocker(DockerConfig{
		Image:    "asdp-sandbox-go:test",
		MemoryMB: 512,
		CPUs:     1.5,
		PIDs:     128,
		UID:      10002,
		GID:      10002,
	})
	args := strings.Join(d.args("asdp-test", Spec{
		HostWorktree: "/host/worktree",
		Command:      []string{"go", "test", "./..."},
		Env:          map[string]string{"FOO": "bar"},
	}), " ")

	for _, want := range []string{
		"--network none",
		"--ipc none",
		"--memory 512m",
		"--cpus 1.5",
		"--pids-limit 128",
		"--cap-drop ALL",
		"--security-opt no-new-privileges",
		"--read-only",
		"--user 10002:10002",
		"--tmpfs /tmp:rw,nosuid,exec,size=1g",
		"-v /host/worktree:/workspace:rw",
		"-w /workspace",
		"-e FOO=bar",
		"asdp-sandbox-go:test go test ./...",
	} {
		assert.Contains(t, args, want)
	}
}

func TestFakeRecordsAndScriptsResults(t *testing.T) {
	t.Parallel()
	f := &Fake{Results: []Result{{ExitCode: 1, Output: "fail"}, {ExitCode: 0}}}
	first, err := f.Run(context.Background(), Spec{Command: []string{"one"}})
	require.NoError(t, err)
	assert.Equal(t, 1, first.ExitCode)
	second, err := f.Run(context.Background(), Spec{Command: []string{"two"}})
	require.NoError(t, err)
	assert.True(t, second.Passed())
	require.Len(t, f.Recorded(), 2)
	assert.False(t, first.Passed())
}

func TestResultPassed(t *testing.T) {
	t.Parallel()
	assert.True(t, Result{ExitCode: 0}.Passed())
	assert.False(t, Result{ExitCode: 1}.Passed())
	assert.False(t, Result{ExitCode: 0, TimedOut: true}.Passed())
}

func TestDockerDefaultTimeout(t *testing.T) {
	t.Parallel()
	d := NewDocker(DockerConfig{Image: "x"})
	assert.Equal(t, 5*time.Minute, d.cfg.DefaultTimeout)
}
