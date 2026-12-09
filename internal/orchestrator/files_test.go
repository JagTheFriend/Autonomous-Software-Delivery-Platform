package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"jagthefriend/ocds/internal/agents"
)

func TestSensitiveChanges(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		".github/workflows/ci.yml":         ".github/workflows/ci.yml",
		"deploy/app.yaml":                  "deploy/app.yaml",
		"agent.md":                         "agent.md",
		"Dockerfile":                       "Dockerfile",
		"go.mod":                           "go.mod",
		"package-lock.json":                "package-lock.json",
		"internal/feature/feature_test.go": "internal/feature/feature_test.go",
	}
	for path, want := range cases {
		assert.Equal(t, want, sensitiveChanges([]agents.FileChange{{Path: path}}), path)
	}
	assert.Empty(t, sensitiveChanges([]agents.FileChange{
		{Path: "internal/feature/feature.go"},
		{Path: "README.md"},
	}))
}

func TestGoTestCommandUsesNonLoginShell(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"sh", "-c", "go test ./..."}, goTestCommand())
}
