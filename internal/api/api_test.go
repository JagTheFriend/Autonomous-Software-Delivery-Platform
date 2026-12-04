package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"jagthefriend/ocds/internal/config"
	"jagthefriend/ocds/internal/domain"
	"jagthefriend/ocds/internal/projects"
)

const testToken = "test-token-1234567890"

type fakeProjectService struct {
	create func(ctx context.Context, ownerID, key string, in projects.CreateInput) (domain.Project, error)
	get    func(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error)
	list   func(ctx context.Context, ownerID, cursor string, limit int) ([]domain.Project, string, error)
}

func (f *fakeProjectService) Create(ctx context.Context, ownerID, key string, in projects.CreateInput) (domain.Project, error) {
	return f.create(ctx, ownerID, key, in)
}

func (f *fakeProjectService) Get(ctx context.Context, ownerID string, id uuid.UUID) (domain.Project, error) {
	return f.get(ctx, ownerID, id)
}

func (f *fakeProjectService) List(ctx context.Context, ownerID, cursor string, limit int) ([]domain.Project, string, error) {
	return f.list(ctx, ownerID, cursor, limit)
}

type fakePinger struct {
	err error
}

func (f fakePinger) Ping(context.Context) error { return f.err }

func newTestServer(t *testing.T, svc ProjectService, pinger Pinger) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Config{
		APIToken:     testToken,
		OwnerID:      "owner-1",
		MaxBodyBytes: 1 << 20,
	}
	e := New(cfg, svc, pinger, logger, func() time.Time {
		return time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	})
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	return srv
}

func validCreateBody() []byte {
	return []byte(`{
		"name":"hello-service",
		"description":"A tiny HTTP service for the smoke test.",
		"prompt":"Build a Go HTTP service with a hello endpoint.",
		"autonomy":"gated",
		"repo":{"url":"https://github.com/example/hello.git"}
	}`)
}

type testResponse struct {
	StatusCode int
	Body       []byte
}

func doJSON(t *testing.T, srv *httptest.Server, method, path string, body []byte, headers map[string]string) *testResponse {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return &testResponse{StatusCode: resp.StatusCode, Body: raw}
}

func decodeError(t *testing.T, resp *testResponse) ErrorResponse {
	t.Helper()
	var out ErrorResponse
	require.NoError(t, json.Unmarshal(resp.Body, &out))
	return out
}

func decodeErrorBytes(t *testing.T, body []byte) ErrorResponse {
	t.Helper()
	var out ErrorResponse
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

func TestAuthRequiredAndErrorShape(t *testing.T) {
	t.Parallel()
	svc := &fakeProjectService{}
	srv := newTestServer(t, svc, fakePinger{})

	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects", nil, nil)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	body := decodeError(t, resp)
	assert.Equal(t, "unauthorized", body.Error.Code)
	assert.NotEmpty(t, body.Error.Message)

	resp = doJSON(t, srv, http.MethodGet, "/api/v1/projects", nil, map[string]string{
		"Authorization": "Bearer wrong-token-123456",
	})
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestCreateProject(t *testing.T) {
	t.Parallel()
	projectID := uuid.New()
	var gotOwner, gotKey string
	var gotInput projects.CreateInput
	svc := &fakeProjectService{
		create: func(_ context.Context, ownerID, key string, in projects.CreateInput) (domain.Project, error) {
			gotOwner, gotKey, gotInput = ownerID, key, in
			start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			return domain.Project{
				ID:                 projectID,
				Name:               in.Name,
				Status:             domain.ProjectStarting,
				Stage:              1,
				Autonomy:           in.Autonomy,
				MaxTimeSeconds:     1800,
				MaxCostMicros:      2000000,
				MaxAttemptsPerGoal: 3,
				StartedAt:          &start,
				CreatedAt:          start,
				UpdatedAt:          start,
			}, nil
		},
	}
	srv := newTestServer(t, svc, fakePinger{})

	resp := doJSON(t, srv, http.MethodPost, "/api/v1/projects", validCreateBody(), map[string]string{
		"Authorization":   "Bearer " + testToken,
		"Idempotency-Key": "key-1",
	})
	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	var out struct {
		Data projectResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body, &out))
	assert.Equal(t, projectID.String(), out.Data.ID)
	assert.Equal(t, "Starting", out.Data.Status)
	assert.Equal(t, 1, out.Data.Stage)
	assert.Equal(t, int64(60), out.Data.TimeUsedSeconds)

	assert.Equal(t, "owner-1", gotOwner)
	assert.Equal(t, "key-1", gotKey)
	assert.Equal(t, "hello-service", gotInput.Name)
	assert.Equal(t, domain.AutonomyGated, gotInput.Autonomy)
	assert.Equal(t, "https://github.com/example/hello.git", gotInput.RepoURL)
}

func TestCreateProjectRequiresIdempotencyKey(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})
	resp := doJSON(t, srv, http.MethodPost, "/api/v1/projects", validCreateBody(), map[string]string{
		"Authorization": "Bearer " + testToken,
	})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Equal(t, "missing_idempotency_key", decodeError(t, resp).Error.Code)
}

func TestCreateProjectRequiresJSON(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects", bytes.NewReader(validCreateBody()))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Idempotency-Key", "key-1")
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnsupportedMediaType, resp.StatusCode)
	assert.Equal(t, "unsupported_media_type", decodeErrorBytes(t, raw).Error.Code)
}

func TestCreateProjectValidation(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})
	resp := doJSON(t, srv, http.MethodPost, "/api/v1/projects", []byte(`{"name":"ab"}`), map[string]string{
		"Authorization":   "Bearer " + testToken,
		"Idempotency-Key": "key-1",
	})
	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	assert.Equal(t, "validation_failed", decodeError(t, resp).Error.Code)
}

func TestCreateProjectIdempotencyConflict(t *testing.T) {
	t.Parallel()
	svc := &fakeProjectService{
		create: func(context.Context, string, string, projects.CreateInput) (domain.Project, error) {
			return domain.Project{}, projects.ErrIdempotencyConflict
		},
	}
	srv := newTestServer(t, svc, fakePinger{})
	resp := doJSON(t, srv, http.MethodPost, "/api/v1/projects", validCreateBody(), map[string]string{
		"Authorization":   "Bearer " + testToken,
		"Idempotency-Key": "key-1",
	})
	assert.Equal(t, http.StatusConflict, resp.StatusCode)
	assert.Equal(t, "idempotency_conflict", decodeError(t, resp).Error.Code)
}

func TestGetProject(t *testing.T) {
	t.Parallel()
	projectID := uuid.New()
	var gotOwner string
	svc := &fakeProjectService{
		get: func(_ context.Context, ownerID string, id uuid.UUID) (domain.Project, error) {
			gotOwner = ownerID
			assert.Equal(t, projectID, id)
			return domain.Project{ID: id, Status: domain.ProjectPlanning, Stage: 1}, nil
		},
	}
	srv := newTestServer(t, svc, fakePinger{})
	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects/"+projectID.String(), nil, map[string]string{
		"Authorization": "Bearer " + testToken,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "owner-1", gotOwner)
}

func TestGetProjectNotFound(t *testing.T) {
	t.Parallel()
	svc := &fakeProjectService{
		get: func(context.Context, string, uuid.UUID) (domain.Project, error) {
			return domain.Project{}, projects.ErrNotFound
		},
	}
	srv := newTestServer(t, svc, fakePinger{})
	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects/"+uuid.NewString(), nil, map[string]string{
		"Authorization": "Bearer " + testToken,
	})
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.Equal(t, "not_found", decodeError(t, resp).Error.Code)
}

func TestGetProjectInvalidID(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})
	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects/not-a-uuid", nil, map[string]string{
		"Authorization": "Bearer " + testToken,
	})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestListProjects(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var gotCursor string
	var gotLimit int
	svc := &fakeProjectService{
		list: func(_ context.Context, ownerID, cursor string, limit int) ([]domain.Project, string, error) {
			assert.Equal(t, "owner-1", ownerID)
			gotCursor, gotLimit = cursor, limit
			return []domain.Project{
				{ID: uuid.New(), Name: "one", Status: domain.ProjectStarting, Stage: 1, CreatedAt: now},
				{ID: uuid.New(), Name: "two", Status: domain.ProjectStarting, Stage: 1, CreatedAt: now},
			}, "next-cursor", nil
		},
	}
	srv := newTestServer(t, svc, fakePinger{})
	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects?limit=2&cursor=abc", nil, map[string]string{
		"Authorization": "Bearer " + testToken,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "abc", gotCursor)
	assert.Equal(t, 2, gotLimit)

	var out listProjectsResponse
	require.NoError(t, json.Unmarshal(resp.Body, &out))
	assert.Len(t, out.Data, 2)
	assert.Equal(t, "next-cursor", out.NextCursor)
}

func TestListProjectsInvalidLimit(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})
	resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects?limit=0", nil, map[string]string{
		"Authorization": "Bearer " + testToken,
	})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestHealthAndReadiness(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})
	resp := doJSON(t, srv, http.MethodGet, "/healthz", nil, nil)
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	srv = newTestServer(t, &fakeProjectService{}, fakePinger{err: errors.New("down")})
	resp = doJSON(t, srv, http.MethodGet, "/readyz", nil, nil)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.Equal(t, "service_unavailable", decodeError(t, resp).Error.Code)
}
