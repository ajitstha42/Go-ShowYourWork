// Package config loads application configuration from defaults and a .env
// file. No other config file formats and no process environment variables are
// read.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/viper"
)

// Config is the typed application configuration passed around by dependency
// injection. Only this package imports viper.
type Config struct {
	Env         string `mapstructure:"env"`
	ServerAddr  string `mapstructure:"server_addr"`
	DatabaseURL string `mapstructure:"database_url"`

	S3Endpoint  string `mapstructure:"s3_endpoint"`
	S3Region    string `mapstructure:"s3_region"`
	S3Bucket    string `mapstructure:"s3_bucket"`
	S3AccessKey string `mapstructure:"s3_access_key"`
	S3SecretKey string `mapstructure:"s3_secret_key"`

	SMTPHost     string `mapstructure:"smtp_host"`
	SMTPPort     int    `mapstructure:"smtp_port"`
	SMTPFrom     string `mapstructure:"smtp_from"`
	SMTPUsername string `mapstructure:"smtp_username"`
	SMTPPassword string `mapstructure:"smtp_password"`
}

// Load builds configuration from defaults and a dotenv file.
//
// If path is empty, ./.env is read when present. If path is non-empty, that
// file must exist and be readable. Precedence: .env > defaults.
//
// Expected keys in .env, e.g.:
//
//	ENV=development
//	SERVER_ADDR=:8000
//	DATABASE_URL=postgres://showyourwork:showyourwork@127.0.0.1:5432/showyourwork?sslmode=disable
//	S3_ENDPOINT=http://127.0.0.1:8333
//	S3_REGION=us-east-1
//	S3_BUCKET=showyourwork
//	S3_ACCESS_KEY=showyourwork
//	S3_SECRET_KEY=showyourwork-secret
//	SMTP_HOST=                  # empty in development logs mail instead of sending
//	SMTP_PORT=587
//	SMTP_FROM=no-reply@showyourwork.local
//	SMTP_USERNAME=
//	SMTP_PASSWORD=
func Load(path string) (*Config, error) {
	v := viper.New()

	v.SetDefault("env", "development")
	v.SetDefault("server_addr", ":8000")
	v.SetDefault("database_url", "postgres://showyourwork:showyourwork@127.0.0.1:5432/showyourwork?sslmode=disable")
	v.SetDefault("s3_endpoint", "http://127.0.0.1:8333")
	v.SetDefault("s3_region", "us-east-1")
	v.SetDefault("s3_bucket", "showyourwork")
	v.SetDefault("s3_access_key", "showyourwork")
	v.SetDefault("s3_secret_key", "showyourwork-secret")
	v.SetDefault("smtp_host", "")
	v.SetDefault("smtp_port", 587)
	v.SetDefault("smtp_from", "no-reply@showyourwork.local")
	v.SetDefault("smtp_username", "")
	v.SetDefault("smtp_password", "")

	if path == "" {
		if _, err := os.Stat(".env"); err == nil {
			path = ".env"
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat .env: %w", err)
		}
	}

	if path != "" {
		v.SetConfigFile(path)
		v.SetConfigType("dotenv")
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("read config %q: %w", path, err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}

	cfg.Env = strings.TrimSpace(cfg.Env)
	cfg.ServerAddr = strings.TrimSpace(cfg.ServerAddr)
	cfg.DatabaseURL = strings.TrimSpace(cfg.DatabaseURL)
	cfg.S3Endpoint = strings.TrimSpace(cfg.S3Endpoint)
	cfg.S3Region = strings.TrimSpace(cfg.S3Region)
	cfg.S3Bucket = strings.TrimSpace(cfg.S3Bucket)
	cfg.S3AccessKey = strings.TrimSpace(cfg.S3AccessKey)
	cfg.S3SecretKey = strings.TrimSpace(cfg.S3SecretKey)
	cfg.SMTPHost = strings.TrimSpace(cfg.SMTPHost)
	cfg.SMTPFrom = strings.TrimSpace(cfg.SMTPFrom)
	cfg.SMTPUsername = strings.TrimSpace(cfg.SMTPUsername)
	cfg.SMTPPassword = strings.TrimSpace(cfg.SMTPPassword)

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &cfg, nil
}

// Validate reports whether the configuration is usable.
func (c *Config) Validate() error {
	if c.Env == "" {
		return errors.New("env must not be empty")
	}
	if c.ServerAddr == "" {
		return errors.New("server_addr must not be empty")
	}
	if _, _, err := net.SplitHostPort(c.ServerAddr); err != nil {
		return fmt.Errorf("server_addr %q must be host:port: %w", c.ServerAddr, err)
	}
	if c.DatabaseURL == "" {
		return errors.New("database_url must not be empty")
	}
	u, err := url.Parse(c.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database_url: %w", err)
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return fmt.Errorf("database_url scheme %q must be postgres or postgresql", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("database_url must include a host")
	}

	if c.S3Endpoint == "" {
		return errors.New("s3_endpoint must not be empty")
	}
	s3u, err := url.Parse(c.S3Endpoint)
	if err != nil {
		return fmt.Errorf("s3_endpoint: %w", err)
	}
	if s3u.Scheme != "http" && s3u.Scheme != "https" {
		return fmt.Errorf("s3_endpoint scheme %q must be http or https", s3u.Scheme)
	}
	if s3u.Host == "" {
		return errors.New("s3_endpoint must include a host")
	}
	if c.S3Region == "" {
		return errors.New("s3_region must not be empty")
	}
	if c.S3Bucket == "" {
		return errors.New("s3_bucket must not be empty")
	}
	if c.S3AccessKey == "" {
		return errors.New("s3_access_key must not be empty")
	}
	if c.S3SecretKey == "" {
		return errors.New("s3_secret_key must not be empty")
	}

	if c.SMTPFrom == "" {
		return errors.New("smtp_from must not be empty")
	}
	if _, err := mail.ParseAddress(c.SMTPFrom); err != nil {
		return fmt.Errorf("smtp_from: %w", err)
	}
	if c.Env == "production" && c.SMTPHost == "" {
		return errors.New("smtp_host must not be empty in production")
	}
	if c.SMTPHost != "" && (c.SMTPPort < 1 || c.SMTPPort > 65535) {
		return fmt.Errorf("smtp_port %d must be between 1 and 65535", c.SMTPPort)
	}
	return nil
}
