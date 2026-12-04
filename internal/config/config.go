// Package config loads and validates environment configuration.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"jagthefriend/ocds/internal/domain"
)

type Config struct {
	Addr         string
	DatabaseURL  string
	APIToken     string
	OwnerID      string
	MaxBodyBytes int64
	AutoMigrate  bool
	LogLevel     slog.Level

	DataDir      string
	HostDataDir  string
	SandboxImage string
	MaxWorkers   int

	Defaults  domain.Limits
	MaxLimits domain.Limits

	AnthropicAPIKey        string
	AnthropicModel         string
	AnthropicInputPerMTok  float64
	AnthropicOutputPerMTok float64
}

func Load() (Config, error) {
	var cfg Config
	cfg.Addr = getenv("ASDP_ADDR", ":8080")
	cfg.DatabaseURL = os.Getenv("ASDP_DATABASE_URL")
	cfg.APIToken = os.Getenv("ASDP_API_TOKEN")
	cfg.OwnerID = getenv("ASDP_OWNER_ID", "local-owner")
	cfg.DataDir = getenv("ASDP_DATA_DIR", "./data")
	cfg.HostDataDir = getenv("ASDP_HOST_DATA_DIR", cfg.DataDir)
	cfg.SandboxImage = getenv("ASDP_SANDBOX_IMAGE", "asdp-sandbox-go:latest")
	cfg.AnthropicAPIKey = os.Getenv("ASDP_ANTHROPIC_API_KEY")
	cfg.AnthropicModel = getenv("ASDP_ANTHROPIC_MODEL", "claude-sonnet-4-5")

	var err error
	if cfg.MaxBodyBytes, err = getenvInt64("ASDP_MAX_BODY_BYTES", 1<<20); err != nil {
		return Config{}, err
	}
	if cfg.AutoMigrate, err = getenvBool("ASDP_AUTO_MIGRATE", true); err != nil {
		return Config{}, err
	}
	if cfg.MaxWorkers, err = getenvInt("ASDP_MAX_WORKERS", 2); err != nil {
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
	if cfg.AnthropicInputPerMTok, err = getenvFloat("ASDP_ANTHROPIC_INPUT_USD_PER_MTOK", 3); err != nil {
		return Config{}, err
	}
	if cfg.AnthropicOutputPerMTok, err = getenvFloat("ASDP_ANTHROPIC_OUTPUT_USD_PER_MTOK", 15); err != nil {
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
	if c.AnthropicInputPerMTok < 0 || c.AnthropicOutputPerMTok < 0 {
		return errors.New("anthropic prices must be non-negative")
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
