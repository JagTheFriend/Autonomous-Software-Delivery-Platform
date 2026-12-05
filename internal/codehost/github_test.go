package codehost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitHubCreateRepoAndPR(t *testing.T) {
	t.Parallel()
	var createPath, prPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer token", r.Header.Get("Authorization"))
		switch r.Method {
		case http.MethodPost:
			switch r.URL.Path {
			case "/user/repos", "/orgs/acme/repos":
				createPath = r.URL.Path
				_ = json.NewEncoder(w).Encode(map[string]any{
					"full_name":      "acme/demo",
					"clone_url":      "https://github.com/acme/demo.git",
					"default_branch": "main",
				})
			default:
				prPath = r.URL.Path
				_ = json.NewEncoder(w).Encode(map[string]any{"html_url": "https://github.com/acme/demo/pull/1"})
			}
		}
	}))
	defer srv.Close()

	gh := NewGitHub(GitHubConfig{Token: "token", Owner: "acme", BaseURL: srv.URL})
	repo, err := gh.CreateRepo(context.Background(), "demo")
	require.NoError(t, err)
	assert.Equal(t, "https://github.com/acme/demo.git", repo.URL)
	assert.Equal(t, "/orgs/acme/repos", createPath)

	url, err := gh.OpenPR(context.Background(), repo, "feature", "main", "title", "body")
	require.NoError(t, err)
	assert.Equal(t, "https://github.com/acme/demo/pull/1", url)
	assert.Equal(t, "/repos/acme/demo/pulls", prPath)
}

func TestGitHubDisabled(t *testing.T) {
	t.Parallel()
	gh := NewGitHub(GitHubConfig{})
	_, err := gh.CreateRepo(context.Background(), "demo")
	assert.ErrorIs(t, err, ErrDisabled)
}

func TestFakeCodehost(t *testing.T) {
	t.Parallel()
	f := &Fake{Repo: Repo{URL: "https://example.test/repo.git"}, PRURL: "https://example.test/pr/1"}
	repo, err := f.CreateRepo(context.Background(), "demo")
	require.NoError(t, err)
	assert.Equal(t, "demo", repo.Name)
	url, err := f.OpenPR(context.Background(), repo, "head", "main", "t", "b")
	require.NoError(t, err)
	assert.Equal(t, f.PRURL, url)
	assert.Equal(t, []string{"demo"}, f.Created)
}
