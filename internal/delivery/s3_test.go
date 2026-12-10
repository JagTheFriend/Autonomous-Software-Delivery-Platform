package delivery

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestS3UploadAndPresign(t *testing.T) {
	t.Parallel()
	var gotBody []byte
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s3 := NewS3(S3Config{
		Endpoint:       strings.TrimPrefix(srv.URL, "http://"),
		PublicEndpoint: "s3.example.test:9000",
		Bucket:         "artifacts",
		AccessKey:      "access",
		SecretKey:      "secret",
		UseSSL:         false,
	})
	url, err := s3.Upload(context.Background(), "projects/1.zip", []byte("zipdata"), "application/zip")
	require.NoError(t, err)
	assert.Equal(t, "/artifacts/projects/1.zip", gotPath)
	assert.Contains(t, gotAuth, "AWS4-HMAC-SHA256 Credential=access/")
	assert.Equal(t, "zipdata", string(gotBody))
	assert.Contains(t, url, "http://s3.example.test:9000/artifacts/projects/1.zip?")
	assert.Contains(t, url, "X-Amz-Signature=")

	presigned, err := s3.PresignGet("projects/1.zip", 0)
	require.NoError(t, err)
	assert.Contains(t, presigned, "http://s3.example.test:9000/artifacts/projects/1.zip?")
	assert.Contains(t, presigned, "X-Amz-Credential=access")
}

func TestFakeStore(t *testing.T) {
	t.Parallel()
	f := &Fake{URL: "https://example.test/artifact.zip"}
	url, err := f.Upload(context.Background(), "key", nil, "application/zip")
	require.NoError(t, err)
	assert.Equal(t, f.URL, url)
	assert.Equal(t, []string{"key"}, f.Keys())
}
