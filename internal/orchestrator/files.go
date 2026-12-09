package orchestrator

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"jagthefriend/ocds/internal/agents"
	"jagthefriend/ocds/internal/domain"
)

// testCommand runs the suite inside the sandbox. It must not use a login shell:
// a login shell reloads PATH from /etc/profile, which drops /usr/local/go/bin
// from the Go image and makes `go` exit 127.
func goTestCommand() []string {
	return []string{"sh", "-c", "go test ./..."}
}

func writeFiles(root string, files []agents.FileChange) error {
	for _, f := range files {
		if err := domain.SafeRelPath(f.Path); err != nil {
			return fmt.Errorf("refuse to write %q: %w", f.Path, err)
		}
		full := filepath.Join(root, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil { //nolint:gosec // sandbox user must read files
			return fmt.Errorf("create directory for %s: %w", f.Path, err)
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil { //nolint:gosec // sandbox user must read files
			return fmt.Errorf("write %s: %w", f.Path, err)
		}
	}
	return nil
}

func readRepoFile(root, rel string) (string, error) {
	if err := domain.SafeRelPath(rel); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // rel is validated by SafeRelPath
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// sensitiveChanges returns a human-readable reason when a worker touches files
// that always require human review.
func sensitiveChanges(files []agents.FileChange) string {
	for _, f := range files {
		lower := strings.ToLower(path.Clean(f.Path))
		base := path.Base(lower)
		switch {
		case strings.HasPrefix(lower, ".github/"),
			strings.HasPrefix(lower, ".gitlab/"),
			strings.HasPrefix(lower, "deploy/"),
			strings.HasPrefix(lower, "k8s/"),
			strings.HasPrefix(lower, "helm/"),
			strings.HasPrefix(lower, "terraform/"),
			strings.HasPrefix(lower, ".circleci/"),
			base == "agent.md",
			base == "dockerfile",
			base == "jenkinsfile",
			base == ".gitlab-ci.yml",
			base == "docker-compose.yml",
			base == "docker-compose.yaml",
			base == "go.mod",
			base == "go.sum",
			base == "package.json",
			base == "package-lock.json",
			base == "pnpm-lock.yaml",
			base == "yarn.lock",
			base == "requirements.txt",
			base == "pyproject.toml",
			base == "poetry.lock",
			base == "cargo.toml",
			base == "cargo.lock",
			base == "gemfile",
			base == "gemfile.lock",
			base == "pom.xml",
			base == "build.gradle",
			base == "build.gradle.kts",
			strings.HasSuffix(lower, "_test.go"):
			return f.Path
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
