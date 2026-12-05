package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"

	"jagthefriend/ocds/internal/domain"
)

type eventResponse struct {
	ID        int64           `json:"id"`
	ProjectID string          `json:"project_id"`
	GoalID    *string         `json:"goal_id,omitempty"`
	ActorType string          `json:"actor_type"`
	ActorID   string          `json:"actor_id"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

func toEventResponse(e domain.EventRecord) eventResponse {
	out := eventResponse{
		ID:        e.ID,
		ProjectID: e.ProjectID.String(),
		ActorType: string(e.ActorType),
		ActorID:   e.ActorID,
		Type:      e.Type,
		Payload:   json.RawMessage(e.Payload),
		CreatedAt: e.CreatedAt,
	}
	if len(out.Payload) == 0 || !json.Valid(out.Payload) {
		out.Payload = json.RawMessage(`{}`)
	}
	if e.GoalID != nil {
		id := e.GoalID.String()
		out.GoalID = &id
	}
	return out
}

func (s *Server) streamEvents(c *echo.Context, projectID uuid.UUID, after int64) error {
	res, err := echo.UnwrapResponse(c.Response())
	if err != nil {
		return newError(http.StatusInternalServerError, "internal_error", "response is not flushable")
	}
	res.Header().Set(echo.HeaderContentType, "text/event-stream")
	res.Header().Set(echo.HeaderCacheControl, "no-cache")
	res.Header().Set("X-Accel-Buffering", "no")
	res.WriteHeader(http.StatusOK)
	res.Flush()

	ctx := c.Request().Context()
	owner := ownerID(c)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-heartbeat.C:
			if _, err := fmt.Fprint(res, ": ping\n\n"); err != nil {
				return nil
			}
			res.Flush()
		case <-ticker.C:
			events, err := s.projects.ListEvents(ctx, owner, projectID, after, 200)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			for _, e := range events {
				payload, err := json.Marshal(toEventResponse(e))
				if err != nil {
					continue
				}
				if _, err := fmt.Fprintf(res, "id: %d\nevent: %s\ndata: %s\n\n", e.ID, e.Type, payload); err != nil {
					return nil
				}
				after = e.ID
			}
			if len(events) > 0 {
				res.Flush()
			}
		}
	}
}
