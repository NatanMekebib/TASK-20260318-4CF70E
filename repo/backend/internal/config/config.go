package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server    ServerConfig    `yaml:"server"`
	Database  DatabaseConfig  `yaml:"database"`
	Auth      AuthConfig      `yaml:"auth"`
	Crypto    CryptoConfig    `yaml:"crypto"`
	Storage   StorageConfig   `yaml:"storage"`
	Scheduler SchedulerConfig `yaml:"scheduler"`
	Match     MatchConfig     `yaml:"match"`
}

type ServerConfig struct {
	Addr                  string `yaml:"addr"`
	StaticDir             string `yaml:"static_dir"`
	RequestTimeoutSeconds int    `yaml:"request_timeout_seconds"`
}

type DatabaseConfig struct {
	DSN                    string `yaml:"dsn"`
	MaxOpenConns           int    `yaml:"max_open_conns"`
	MaxIdleConns           int    `yaml:"max_idle_conns"`
	ConnMaxLifetimeSeconds int    `yaml:"conn_max_lifetime_seconds"`
}

type AuthConfig struct {
	JWTSecretFile       string `yaml:"jwt_secret_file"`
	TokenTTLHours       int    `yaml:"token_ttl_hours"`
	BcryptCost          int    `yaml:"bcrypt_cost"`
	LoginMaxAttempts    int    `yaml:"login_max_attempts"`
	LoginLockoutMinutes int    `yaml:"login_lockout_minutes"`
}

type CryptoConfig struct {
	DataKeyFile string `yaml:"data_key_file"`
}

type StorageConfig struct {
	UploadsDir       string `yaml:"uploads_dir"`
	ChunksDir        string `yaml:"chunks_dir"`
	ExportsDir       string `yaml:"exports_dir"`
	ChunkSizeBytes   int64  `yaml:"chunk_size_bytes"`
	ChunkTTLHours    int    `yaml:"chunk_ttl_hours"`
	MaxFileSizeBytes int64  `yaml:"max_file_size_bytes"`
}

type SchedulerConfig struct {
	TickSeconds              int `yaml:"tick_seconds"`
	ExpiryReminderWindowDays int `yaml:"expiry_reminder_window_days"`
}

type MatchConfig struct {
	SimilarThreshold float64 `yaml:"similar_threshold"`
	SimilarTopN      int     `yaml:"similar_top_n"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.applyDefaults()
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Server.RequestTimeoutSeconds == 0 {
		c.Server.RequestTimeoutSeconds = 60
	}
	if c.Auth.TokenTTLHours == 0 {
		c.Auth.TokenTTLHours = 8
	}
	if c.Auth.BcryptCost == 0 {
		c.Auth.BcryptCost = 12
	}
	if c.Auth.LoginMaxAttempts == 0 {
		c.Auth.LoginMaxAttempts = 5
	}
	if c.Auth.LoginLockoutMinutes == 0 {
		c.Auth.LoginLockoutMinutes = 15
	}
	if c.Storage.ChunkSizeBytes == 0 {
		c.Storage.ChunkSizeBytes = 5 * 1024 * 1024
	}
	if c.Storage.ChunkTTLHours == 0 {
		c.Storage.ChunkTTLHours = 24
	}
	if c.Storage.MaxFileSizeBytes == 0 {
		c.Storage.MaxFileSizeBytes = 10 * 1024 * 1024 * 1024
	}
	if c.Scheduler.TickSeconds == 0 {
		c.Scheduler.TickSeconds = 60
	}
	if c.Scheduler.ExpiryReminderWindowDays == 0 {
		c.Scheduler.ExpiryReminderWindowDays = 30
	}
	if c.Match.SimilarThreshold == 0 {
		c.Match.SimilarThreshold = 0.35
	}
	if c.Match.SimilarTopN == 0 {
		c.Match.SimilarTopN = 10
	}
}

func (c *Config) TokenTTL() time.Duration {
	return time.Duration(c.Auth.TokenTTLHours) * time.Hour
}

func (c *Config) LockoutDuration() time.Duration {
	return time.Duration(c.Auth.LoginLockoutMinutes) * time.Minute
}

func (c *Config) ChunkTTL() time.Duration {
	return time.Duration(c.Storage.ChunkTTLHours) * time.Hour
}
