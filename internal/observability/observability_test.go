package observability

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricsEndpointAndMiddleware(t *testing.T) {
	t.Parallel()
	o, err := New(context.Background(), Config{ServiceName: "test", SampleRatio: 0.1})
	require.NoError(t, err)
	defer func() { _ = o.Shutdown(context.Background()) }()

	e := echo.New()
	e.Use(o.Middleware())
	e.GET("/thing", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })
	e.GET("/metrics", echo.WrapHandler(o.MetricsHandler()))

	req := httptest.NewRequest(http.MethodGet, "/thing", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, strings.Contains(rec.Body.String(), "asdp_http_requests_total"))
}

func TestNilObservabilityIsSafe(t *testing.T) {
	t.Parallel()
	var o *Observability
	assert.Equal(t, http.StatusNotFound, statusOf(o.MetricsHandler()))
	require.NoError(t, o.Shutdown(context.Background()))
}

func statusOf(h http.Handler) int {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec.Code
}
