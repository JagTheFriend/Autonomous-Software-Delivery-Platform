package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadFakeProvider(t *testing.T) {
	t.Setenv("ASDP_DATABASE_URL", "postgres://user:pass@localhost:5432/asdp")
	t.Setenv("ASDP_LLM", "fake")
	t.Setenv("ASDP_DATA_DIR", "./data")
	t.Setenv("ASDP_HOST_DATA_DIR", "/data")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, "fake", cfg.LLM.Provider)
	assert.Equal(t, "/data", cfg.HostDataDir)
	assert.Equal(t, 1.0, cfg.OTEL.SampleRatio)
}

func TestLoadAnthropicRequiresKey(t *testing.T) {
	t.Setenv("ASDP_DATABASE_URL", "postgres://user:pass@localhost:5432/asdp")
	t.Setenv("ASDP_LLM", "anthropic")
	t.Setenv("ASDP_ANTHROPIC_API_KEY", "")
	_, err := Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ASDP_ANTHROPIC_API_KEY")
}

func TestValidateServer(t *testing.T) {
	t.Parallel()
	cfg := Config{DatabaseURL: "postgres://x", APIToken: "0123456789abcdef", OwnerID: "owner"}
	require.NoError(t, cfg.ValidateServer())
	cfg.APIToken = "short"
	require.Error(t, cfg.ValidateServer())
}

func TestS3Enabled(t *testing.T) {
	t.Parallel()
	assert.False(t, S3Config{}.Enabled())
	assert.True(t, S3Config{Endpoint: "e", Bucket: "b", AccessKey: "a", SecretKey: "s"}.Enabled())
}

func TestInvalidSampleRatio(t *testing.T) {
	t.Setenv("ASDP_DATABASE_URL", "postgres://user:pass@localhost:5432/asdp")
	t.Setenv("ASDP_LLM", "fake")
	t.Setenv("ASDP_OTEL_SAMPLE_RATIO", "2")
	_, err := Load()
	require.Error(t, err)
}
