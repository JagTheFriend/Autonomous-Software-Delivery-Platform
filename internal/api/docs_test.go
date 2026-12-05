package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDocsAndOpenAPIArePublished(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, &fakeProjectService{}, fakePinger{})

	resp := doJSON(t, srv, http.MethodGet, "/docs", nil, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, string(resp.Body), "SwaggerUIBundle")

	resp = doJSON(t, srv, http.MethodGet, "/openapi.yaml", nil, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.True(t, strings.Contains(string(resp.Body), "openapi: 3.0.3"))
	assert.Contains(t, string(resp.Body), "/human-tasks/{id}/resolve")
}
