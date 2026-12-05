package delivery

import (
	"context"
	"sync"
)

type Fake struct {
	mu      sync.Mutex
	URL     string
	Uploads []string
	Err     error
}

func (f *Fake) Upload(_ context.Context, key string, _ []byte, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	f.Uploads = append(f.Uploads, key)
	return f.URL, nil
}

func (f *Fake) Keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Uploads...)
}
