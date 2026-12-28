// Package config loads application configuration from defaults and a .env
// file. No other config file formats and no process environment variables are
// read.
package config

import (
	"errors"
	"fmt"
	"net"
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
func Load(path string) (*Config, error) {
	v := viper.New()

	v.SetDefault("env", "development")
	v.SetDefault("server_addr", ":8000")
	v.SetDefault("database_url", "postgres://showyourwork:showyourwork@127.0.0.1:5432/showyourwork?sslmode=disable")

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
	return nil
}
