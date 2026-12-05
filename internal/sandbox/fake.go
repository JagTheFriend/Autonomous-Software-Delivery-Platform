package sandbox

import (
	"context"
	"sync"
)

// Fake records calls and returns scripted results. Tests use it to avoid
// Docker entirely.
type Fake struct {
	mu      sync.Mutex
	Results []Result
	Handler func(Spec) Result
	Calls   []Spec
	Err     error
}

func (f *Fake) Run(_ context.Context, spec Spec) (Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, spec)
	if f.Err != nil {
		return Result{}, f.Err
	}
	if f.Handler != nil {
		return f.Handler(spec), nil
	}
	if len(f.Results) == 0 {
		return Result{ExitCode: 0}, nil
	}
	r := f.Results[0]
	f.Results = f.Results[1:]
	return r, nil
}

func (f *Fake) Recorded() []Spec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Spec(nil), f.Calls...)
}
