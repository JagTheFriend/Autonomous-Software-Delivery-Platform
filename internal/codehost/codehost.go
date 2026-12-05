// Package codehost creates repositories and opens pull requests.
package codehost

import (
	"context"
	"errors"
)

var ErrDisabled = errors.New("code host is not configured")

type Repo struct {
	Owner         string
	Name          string
	URL           string
	DefaultBranch string
}

type Client interface {
	CreateRepo(ctx context.Context, name string) (Repo, error)
	OpenPR(ctx context.Context, repo Repo, head, base, title, body string) (string, error)
}
