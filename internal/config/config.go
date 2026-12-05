// Package config loads and validates environment configuration.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"jagthefriend/ocds/internal/domain"
)

type LLMConfig struct {
	Provider       string
	APIKey         string
	Model          string
	MaxTokens      int
	InputPerMTok   float64
	OutputPerMTok  float64
	RequestTimeout time.Duration
}

type SandboxConfig struct {
	Image    string
	Timeout  time.Duration
	MemoryMB int64
	CPUs     float64
	PIDs     int
	UID      int
	GID      int
}

type GitHubConfig struct {
	Token        string
	Owner        string
	TemplateRepo string
}

type S3Config struct {
	Endpoint   string
	Bucket     string
	AccessKey  string
	SecretKey  string
	Region     string
	UseSSL     bool
	PresignTTL time.Duration
}

type OTELConfig struct {
	ServiceName string
	Endpoint    string
	Insecure    bool
	SampleRatio float64
}

func (s S3Config) Enabled() bool {
	return s.Endpoint != "" && s.Bucket != "" && s.AccessKey != "" && s.SecretKey != ""
}

type Config struct {
	Addr         string
	DatabaseURL  string
	APIToken     string
	OwnerID      string
	MaxBodyBytes int64
	AutoMigrate  bool
	LogLevel     slog.Level

	DataDir     string
	HostDataDir string
	MaxWorkers  int

	Defaults  domain.Limits
	MaxLimits domain.Limits

	LLM     LLMConfig
	Sandbox SandboxConfig
	GitHub  GitHubConfig
	S3      S3Config
	OTEL    OTELConfig

	MaxGoals     int
	PlanRetries  int
	TestRegens   int
	HumanTaskTTL time.Duration
	AgentTimeout time.Duration
}

func Load() (Config, error) {
	var cfg Config
	cfg.Addr = getenv("ASDP_ADDR", ":8080")
	cfg.DatabaseURL = os.Getenv("ASDP_DATABASE_URL")
	cfg.APIToken = os.Getenv("ASDP_API_TOKEN")
	cfg.OwnerID = getenv("ASDP_OWNER_ID", "local-owner")
	cfg.DataDir = getenv("ASDP_DATA_DIR", "./data")
	cfg.HostDataDir = getenv("ASDP_HOST_DATA_DIR", cfg.DataDir)

	cfg.LLM.Provider = getenv("ASDP_LLM", "anthropic")
	cfg.LLM.APIKey = os.Getenv("ASDP_ANTHROPIC_API_KEY")
	cfg.LLM.Model = getenv("ASDP_ANTHROPIC_MODEL", "claude-sonnet-4-5")

	cfg.Sandbox.Image = getenv("ASDP_SANDBOX_IMAGE", "asdp-sandbox-go:latest")

	cfg.GitHub.Token = os.Getenv("ASDP_GITHUB_TOKEN")
	cfg.GitHub.Owner = os.Getenv("ASDP_GITHUB_OWNER")
	cfg.GitHub.TemplateRepo = os.Getenv("ASDP_GITHUB_TEMPLATE_REPO")

	cfg.S3.Endpoint = os.Getenv("ASDP_S3_ENDPOINT")
	cfg.S3.Bucket = os.Getenv("ASDP_S3_BUCKET")
	cfg.S3.AccessKey = os.Getenv("ASDP_S3_ACCESS_KEY")
	cfg.S3.SecretKey = os.Getenv("ASDP_S3_SECRET_KEY")
	cfg.S3.Region = getenv("ASDP_S3_REGION", "us-east-1")

	var err error
	cfg.OTEL.ServiceName = getenv("ASDP_OTEL_SERVICE_NAME", "asdp")
	cfg.OTEL.Endpoint = os.Getenv("ASDP_OTEL_ENDPOINT")
	if cfg.OTEL.Insecure, err = getenvBool("ASDP_OTEL_INSECURE", true); err != nil {
		return Config{}, err
	}
	if cfg.OTEL.SampleRatio, err = getenvFloat("ASDP_OTEL_SAMPLE_RATIO", 1); err != nil {
		return Config{}, err
	}
	if cfg.MaxBodyBytes, err = getenvInt64("ASDP_MAX_BODY_BYTES", 1<<20); err != nil {
		return Config{}, err
	}
	if cfg.AutoMigrate, err = getenvBool("ASDP_AUTO_MIGRATE", true); err != nil {
		return Config{}, err
	}
	if cfg.MaxWorkers, err = getenvInt("ASDP_MAX_WORKERS", 2); err != nil {
		return Config{}, err
	}
	if cfg.MaxGoals, err = getenvInt("ASDP_MAX_GOALS", 20); err != nil {
		return Config{}, err
	}
	if cfg.PlanRetries, err = getenvInt("ASDP_PLAN_RETRIES", 2); err != nil {
		return Config{}, err
	}
	if cfg.TestRegens, err = getenvInt("ASDP_TEST_REGENERATIONS", 3); err != nil {
		return Config{}, err
	}
	if cfg.LLM.MaxTokens, err = getenvInt("ASDP_LLM_MAX_TOKENS", 4096); err != nil {
		return Config{}, err
	}
	if cfg.Sandbox.MemoryMB, err = getenvInt64("ASDP_SANDBOX_MEMORY_MB", 1024); err != nil {
		return Config{}, err
	}
	if cfg.Sandbox.PIDs, err = getenvInt("ASDP_SANDBOX_PIDS", 256); err != nil {
		return Config{}, err
	}
	if cfg.Sandbox.UID, err = getenvInt("ASDP_SANDBOX_UID", 10002); err != nil {
		return Config{}, err
	}
	if cfg.Sandbox.GID, err = getenvInt("ASDP_SANDBOX_GID", 10002); err != nil {
		return Config{}, err
	}
	if cfg.Sandbox.CPUs, err = getenvFloat("ASDP_SANDBOX_CPUS", 1); err != nil {
		return Config{}, err
	}
	if cfg.LLM.RequestTimeout, err = getenvDuration("ASDP_LLM_TIMEOUT", 2*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.Sandbox.Timeout, err = getenvDuration("ASDP_SANDBOX_TIMEOUT", 5*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.HumanTaskTTL, err = getenvDuration("ASDP_HUMAN_TASK_TTL", 72*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.AgentTimeout, err = getenvDuration("ASDP_AGENT_TIMEOUT", 5*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.S3.PresignTTL, err = getenvDuration("ASDP_S3_PRESIGN_TTL", 7*24*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.Defaults.MaxTimeSeconds, err = getenvInt64("ASDP_DEFAULT_MAX_TIME_SECONDS", 3600); err != nil {
		return Config{}, err
	}
	if cfg.Defaults.MaxCostMicros, err = getenvInt64("ASDP_DEFAULT_MAX_COST_MICROS", 5_000_000); err != nil {
		return Config{}, err
	}
	if cfg.Defaults.MaxAttemptsPerGoal, err = getenvInt("ASDP_DEFAULT_MAX_ATTEMPTS", 3); err != nil {
		return Config{}, err
	}
	if cfg.MaxLimits.MaxTimeSeconds, err = getenvInt64("ASDP_MAX_TIME_SECONDS", 86_400); err != nil {
		return Config{}, err
	}
	if cfg.MaxLimits.MaxCostMicros, err = getenvInt64("ASDP_MAX_COST_MICROS", 50_000_000); err != nil {
		return Config{}, err
	}
	if cfg.MaxLimits.MaxAttemptsPerGoal, err = getenvInt("ASDP_MAX_ATTEMPTS", 10); err != nil {
		return Config{}, err
	}
	if cfg.LLM.InputPerMTok, err = getenvFloat("ASDP_ANTHROPIC_INPUT_USD_PER_MTOK", 3); err != nil {
		return Config{}, err
	}
	if cfg.LLM.OutputPerMTok, err = getenvFloat("ASDP_ANTHROPIC_OUTPUT_USD_PER_MTOK", 15); err != nil {
		return Config{}, err
	}
	if cfg.S3.UseSSL, err = getenvBool("ASDP_S3_USE_SSL", true); err != nil {
		return Config{}, err
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(getenv("ASDP_LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("ASDP_LOG_LEVEL: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) ValidateServer() error {
	if c.DatabaseURL == "" {
		return errors.New("ASDP_DATABASE_URL is required")
	}
	if len(c.APIToken) < 16 {
		return errors.New("ASDP_API_TOKEN must be at least 16 characters")
	}
	if c.OwnerID == "" {
		return errors.New("ASDP_OWNER_ID must not be empty")
	}
	return nil
}

func (c Config) validate() error {
	if c.DatabaseURL == "" {
		return errors.New("ASDP_DATABASE_URL is required")
	}
	if c.MaxBodyBytes <= 0 {
		return errors.New("ASDP_MAX_BODY_BYTES must be positive")
	}
	if c.MaxWorkers <= 0 {
		return errors.New("ASDP_MAX_WORKERS must be positive")
	}
	if c.MaxGoals <= 0 || c.MaxGoals > 100 {
		return errors.New("ASDP_MAX_GOALS must be between 1 and 100")
	}
	if c.PlanRetries < 0 || c.TestRegens < 0 {
		return errors.New("retry counts must not be negative")
	}
	if c.DataDir == "" || c.HostDataDir == "" {
		return errors.New("ASDP_DATA_DIR and ASDP_HOST_DATA_DIR must not be empty")
	}
	if c.Defaults.MaxTimeSeconds <= 0 || c.Defaults.MaxCostMicros <= 0 || c.Defaults.MaxAttemptsPerGoal <= 0 {
		return errors.New("default limits must be positive")
	}
	if c.MaxLimits.MaxTimeSeconds < c.Defaults.MaxTimeSeconds ||
		c.MaxLimits.MaxCostMicros < c.Defaults.MaxCostMicros ||
		c.MaxLimits.MaxAttemptsPerGoal < c.Defaults.MaxAttemptsPerGoal {
		return errors.New("maximum limits must be >= default limits")
	}
	if c.LLM.Provider != "anthropic" && c.LLM.Provider != "fake" {
		return errors.New("ASDP_LLM must be anthropic or fake")
	}
	if c.LLM.Provider == "anthropic" && c.LLM.APIKey == "" {
		return errors.New("ASDP_ANTHROPIC_API_KEY is required when ASDP_LLM=anthropic")
	}
	if c.LLM.InputPerMTok < 0 || c.LLM.OutputPerMTok < 0 {
		return errors.New("anthropic prices must be non-negative")
	}
	if c.Sandbox.Image == "" || c.Sandbox.Timeout <= 0 {
		return errors.New("sandbox image and timeout are required")
	}
	if c.OTEL.SampleRatio <= 0 || c.OTEL.SampleRatio > 1 {
		return errors.New("ASDP_OTEL_SAMPLE_RATIO must be between 0 and 1")
	}
	if c.HumanTaskTTL <= 0 {
		return errors.New("ASDP_HUMAN_TASK_TTL must be positive")
	}
	return nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getenvInt64(key string, fallback int64) (int64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}

func getenvInt(key string, fallback int) (int, error) {
	v, err := getenvInt64(key, int64(fallback))
	return int(v), err
}

func getenvFloat(key string, fallback float64) (float64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}

func getenvBool(key string, fallback bool) (bool, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}

func getenvDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}
