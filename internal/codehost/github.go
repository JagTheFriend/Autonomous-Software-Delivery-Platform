package codehost

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.github.com"

type GitHubConfig struct {
	Token        string
	Owner        string
	TemplateRepo string // "owner/name"
	BaseURL      string
	HTTPClient   *http.Client
}

type GitHub struct {
	token    string
	owner    string
	template string
	baseURL  string
	client   *http.Client
}

func NewGitHub(cfg GitHubConfig) *GitHub {
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &GitHub{
		token:    cfg.Token,
		owner:    cfg.Owner,
		template: cfg.TemplateRepo,
		baseURL:  strings.TrimRight(baseURL, "/"),
		client:   client,
	}
}

func (g *GitHub) Enabled() bool {
	return g.token != ""
}

func (g *GitHub) CreateRepo(ctx context.Context, name string) (Repo, error) {
	if g.token == "" {
		return Repo{}, ErrDisabled
	}
	if g.template != "" {
		parts := strings.SplitN(g.template, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return Repo{}, fmt.Errorf("ASDP_GITHUB_TEMPLATE_REPO must be owner/name")
		}
		body := map[string]any{"owner": g.owner, "name": name, "private": true}
		var out struct {
			FullName      string `json:"full_name"`
			CloneURL      string `json:"clone_url"`
			DefaultBranch string `json:"default_branch"`
		}
		path := fmt.Sprintf("/repos/%s/%s/generate", parts[0], parts[1])
		if err := g.do(ctx, http.MethodPost, path, body, &out); err != nil {
			return Repo{}, err
		}
		return Repo{Owner: g.owner, Name: name, URL: out.CloneURL, DefaultBranch: branchOrMain(out.DefaultBranch)}, nil
	}

	body := map[string]any{"name": name, "private": true, "auto_init": true}
	var out struct {
		FullName      string `json:"full_name"`
		CloneURL      string `json:"clone_url"`
		DefaultBranch string `json:"default_branch"`
	}
	path := "/user/repos"
	if g.owner != "" {
		path = "/orgs/" + g.owner + "/repos"
	}
	if err := g.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return Repo{}, err
	}
	return Repo{Owner: g.owner, Name: name, URL: out.CloneURL, DefaultBranch: branchOrMain(out.DefaultBranch)}, nil
}

func (g *GitHub) OpenPR(ctx context.Context, repo Repo, head, base, title, body string) (string, error) {
	if g.token == "" {
		return "", ErrDisabled
	}
	owner := repo.Owner
	if owner == "" {
		owner = g.owner
	}
	payload := map[string]any{"title": title, "head": head, "base": base, "body": body}
	var out struct {
		HTMLURL string `json:"html_url"`
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls", owner, repo.Name)
	if err := g.do(ctx, http.MethodPost, path, payload, &out); err != nil {
		return "", err
	}
	if out.HTMLURL == "" {
		return "", fmt.Errorf("github did not return a pull request url")
	}
	return out.HTMLURL, nil
}

func (g *GitHub) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal github request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("create github request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("call github: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("github status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("decode github response: %w", err)
	}
	return nil
}

func branchOrMain(branch string) string {
	if branch == "" {
		return "main"
	}
	return branch
}
