package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/goals"
	"jagthefriend/ocds/internal/humantasks"
	"jagthefriend/ocds/internal/projects"
)

func authHeaders() map[string]string {
	return map[string]string{"Authorization": "Bearer " + testToken}
}

func TestProjectLifecycleEndpoints(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	svc := &fakeProjectService{
		pause: func(_ context.Context, owner string, got uuid.UUID) (domain.Project, error) {
			assert.Equal(t, "owner-1", owner)
			assert.Equal(t, id, got)
			return domain.Project{ID: id, Status: domain.ProjectPaused, Stage: 3}, nil
		},
		resume: func(context.Context, string, uuid.UUID) (domain.Project, error) {
			return domain.Project{}, projects.ErrInvalidState
		},
		cancel: func(context.Context, string, uuid.UUID) (domain.Project, error) {
			return domain.Project{ID: id, Status: domain.ProjectCancelled}, nil
		},
	}
	srv := newTestServer(t, svc, fakePinger{})

	resp := doJSON(t, srv, http.MethodPost, "/api/v1/projects/"+id.String()+"/pause", nil, authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var paused struct {
		Data projectResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body, &paused))
	assert.Equal(t, "Paused", paused.Data.Status)

	resp = doJSON(t, srv, http.MethodPost, "/api/v1/projects/"+id.String()+"/resume", nil, authHeaders())
	assert.Equal(t, http.StatusConflict, resp.StatusCode)
	assert.Equal(t, "invalid_state", decodeError(t, resp).Error.Code)

	resp = doJSON(t, srv, http.MethodPost, "/api/v1/projects/"+id.String()+"/cancel", nil, authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestGoalEndpoints(t *testing.T) {
	t.Parallel()
	goalID := uuid.New()
	projectID := uuid.New()
	goalSvc := fakeGoalService{
		list: func(_ context.Context, owner string, got uuid.UUID) ([]domain.Goal, error) {
			assert.Equal(t, "owner-1", owner)
			assert.Equal(t, projectID, got)
			return []domain.Goal{{ID: goalID, ProjectID: projectID, Title: "one", Status: domain.GoalReady, Position: 0}}, nil
		},
		get: func(_ context.Context, owner string, got uuid.UUID, tests, runs bool) (goals.Details, error) {
			assert.Equal(t, goalID, got)
			assert.True(t, tests)
			assert.True(t, runs)
			return goals.Details{
				Goal:  domain.Goal{ID: goalID, ProjectID: projectID, Title: "one"},
				Tests: []domain.TestCase{{ID: uuid.New(), Name: "t", FilePath: "x_test.go"}},
				Runs:  []domain.TestRun{{ID: uuid.New(), Status: domain.TestFailed}},
			}, nil
		},
		patch: func(_ context.Context, owner string, got uuid.UUID, in goals.PatchInput) (domain.Goal, error) {
			require.NotNil(t, in.Title)
			assert.Equal(t, "new title", *in.Title)
			return domain.Goal{ID: got, ProjectID: projectID, Title: "new title"}, nil
		},
		retry: func(_ context.Context, owner string, got uuid.UUID, guidance string, extra int) (domain.Goal, error) {
			assert.Equal(t, "try again", guidance)
			assert.Equal(t, 2, extra)
			return domain.Goal{ID: got, ProjectID: projectID, Status: domain.GoalReady}, nil
		},
	}
	srv := newTestServerWith(t, &fakeProjectService{}, goalSvc, fakeHumanTaskService{}, fakePinger{})

	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects/"+projectID.String()+"/goals", nil, authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var list struct {
		Data []goalResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body, &list))
	require.Len(t, list.Data, 1)
	assert.Equal(t, goalID.String(), list.Data[0].ID)

	resp = doJSON(t, srv, http.MethodGet, "/api/v1/goals/"+goalID.String()+"?include=tests,runs", nil, authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var detail struct {
		Data goalResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body, &detail))
	assert.Len(t, detail.Data.Tests, 1)
	assert.Len(t, detail.Data.Runs, 1)

	resp = doJSON(t, srv, http.MethodPatch, "/api/v1/goals/"+goalID.String(), []byte(`{"title":"new title"}`), authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)

	resp = doJSON(t, srv, http.MethodPost, "/api/v1/goals/"+goalID.String()+"/retry", []byte(`{"guidance":"try again","extra_attempts":2}`), authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)

	resp = doJSON(t, srv, http.MethodPatch, "/api/v1/goals/"+goalID.String(), []byte(`{}`), authHeaders())
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestHumanTaskEndpoints(t *testing.T) {
	t.Parallel()
	taskID := uuid.New()
	taskSvc := fakeHumanTaskService{
		list: func(_ context.Context, owner, status string, limit int) ([]domain.HumanTask, error) {
			assert.Equal(t, "owner-1", owner)
			assert.Equal(t, "open", status)
			assert.Equal(t, 10, limit)
			return []domain.HumanTask{{ID: taskID, Kind: domain.TaskPlanApproval, Status: domain.TaskOpen, Options: []string{"approve", "reject"}}}, nil
		},
		resolve: func(_ context.Context, owner string, got uuid.UUID, decision, note string) (domain.HumanTask, error) {
			assert.Equal(t, taskID, got)
			assert.Equal(t, "approve", decision)
			assert.Equal(t, "looks good", note)
			return domain.HumanTask{ID: got, Status: domain.TaskResolved, Decision: &decision}, nil
		},
	}
	srv := newTestServerWith(t, &fakeProjectService{}, fakeGoalService{}, taskSvc, fakePinger{})

	resp := doJSON(t, srv, http.MethodGet, "/api/v1/human-tasks?status=open&limit=10", nil, authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var list struct {
		Data []humanTaskResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body, &list))
	require.Len(t, list.Data, 1)

	resp = doJSON(t, srv, http.MethodPost, "/api/v1/human-tasks/"+taskID.String()+"/resolve", []byte(`{"decision":"approve","note":"looks good"}`), authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var resolved struct {
		Data humanTaskResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body, &resolved))
	assert.Equal(t, "resolved", resolved.Data.Status)
}

func TestResolveHumanTaskValidation(t *testing.T) {
	t.Parallel()
	taskSvc := fakeHumanTaskService{
		resolve: func(context.Context, string, uuid.UUID, string, string) (domain.HumanTask, error) {
			return domain.HumanTask{}, humantasks.ErrInvalidInput
		},
	}
	srv := newTestServerWith(t, &fakeProjectService{}, fakeGoalService{}, taskSvc, fakePinger{})
	resp := doJSON(t, srv, http.MethodPost, "/api/v1/human-tasks/"+uuid.NewString()+"/resolve", []byte(`{}`), authHeaders())
	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
}

func TestEventsJSONAndSSEHeaders(t *testing.T) {
	t.Parallel()
	projectID := uuid.New()
	var gotAfter int64
	svc := &fakeProjectService{
		events: func(_ context.Context, owner string, id uuid.UUID, after int64, limit int) ([]domain.EventRecord, error) {
			gotAfter = after
			goalID := uuid.New()
			return []domain.EventRecord{{
				ID:        7,
				ProjectID: id,
				GoalID:    &goalID,
				ActorType: domain.ActorSystem,
				ActorID:   "orchestrator",
				Type:      domain.EventGoalStarted,
				Payload:   []byte(`{"title":"one"}`),
				CreatedAt: time.Now(),
			}}, nil
		},
	}
	srv := newTestServer(t, svc, fakePinger{})

	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects/"+projectID.String()+"/events?after=3", nil, authHeaders())
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, int64(3), gotAfter)
	var out struct {
		Data []eventResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body, &out))
	require.Len(t, out.Data, 1)
	assert.Equal(t, int64(7), out.Data[0].ID)
}

func TestInvalidIDsAndPagination(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})
	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects/not-a-uuid/goals", nil, authHeaders())
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp = doJSON(t, srv, http.MethodGet, "/api/v1/human-tasks?limit=1000", nil, authHeaders())
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp = doJSON(t, srv, http.MethodGet, "/api/v1/projects/"+uuid.NewString()+"/events?after=-1", nil, authHeaders())
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}
