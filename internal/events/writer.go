// Package events writes the append-only event log inside a caller's transaction.
package events

import (
	"context"
	"fmt"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/store/sqlc"
)

type Writer struct{}

func (Writer) Write(ctx context.Context, q *sqlc.Queries, e domain.Event) error {
	_, err := q.InsertEvent(ctx, sqlc.InsertEventParams{
		ProjectID: e.ProjectID,
		GoalID:    e.GoalID,
		ActorType: string(e.ActorType),
		ActorID:   e.ActorID,
		Type:      e.Type,
		Payload:   e.Payload,
	})
	if err != nil {
		return fmt.Errorf("insert event %q: %w", e.Type, err)
	}
	return nil
}
