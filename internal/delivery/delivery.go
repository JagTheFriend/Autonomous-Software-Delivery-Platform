// Package delivery stores the packaged project artifact.
package delivery

import "context"

type Store interface {
	Upload(ctx context.Context, key string, data []byte, contentType string) (string, error)
}
