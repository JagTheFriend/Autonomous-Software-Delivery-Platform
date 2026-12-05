package codehost

import (
	"context"
	"sync"
)

type Fake struct {
	mu      sync.Mutex
	Repo    Repo
	PRURL   string
	Created []string
	PRs     []string
	Err     error
}

func (f *Fake) CreateRepo(_ context.Context, name string) (Repo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return Repo{}, f.Err
	}
	f.Created = append(f.Created, name)
	repo := f.Repo
	repo.Name = name
	return repo, nil
}

func (f *Fake) OpenPR(_ context.Context, _ Repo, head, base, title, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	f.PRs = append(f.PRs, head+"->"+base+": "+title)
	return f.PRURL, nil
}
