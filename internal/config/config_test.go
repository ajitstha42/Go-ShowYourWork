package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadDefaults(t *testing.T) {
	t.Chdir(t.TempDir())

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Env != "development" {
		t.Errorf("Env = %q, want development", cfg.Env)
	}
	if cfg.ServerAddr != ":8000" {
		t.Errorf("ServerAddr = %q, want :8000", cfg.ServerAddr)
	}
	if cfg.DatabaseURL != "postgres://showyourwork:showyourwork@127.0.0.1:5432/showyourwork?sslmode=disable" {
		t.Errorf("DatabaseURL = %q, want dev default", cfg.DatabaseURL)
	}
}

func TestLoadDotEnvFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	path := writeFile(t, dir, "test.env", "ENV=test\nSERVER_ADDR=:9090\nDATABASE_URL=postgres://user:pass@127.0.0.1:5432/test?sslmode=disable\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Env != "test" {
		t.Errorf("Env = %q, want test", cfg.Env)
	}
	if cfg.ServerAddr != ":9090" {
		t.Errorf("ServerAddr = %q, want :9090", cfg.ServerAddr)
	}
	if cfg.DatabaseURL != "postgres://user:pass@127.0.0.1:5432/test?sslmode=disable" {
		t.Errorf("DatabaseURL = %q, want test env value", cfg.DatabaseURL)
	}
}

func TestLoadDefaultDotEnvWhenPresent(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	writeFile(t, dir, ".env", "ENV=staging\n")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Env != "staging" {
		t.Errorf("Env = %q, want staging", cfg.Env)
	}
	if cfg.ServerAddr != ":8000" {
		t.Errorf("ServerAddr = %q, want default :8000", cfg.ServerAddr)
	}
}

func TestLoadIgnoresOtherFilesAndProcessEnv(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	writeFile(t, dir, "config.yaml", "env: staging\nserver_addr: \":1111\"\n")
	t.Setenv("ENV", "production")
	t.Setenv("SERVER_ADDR", ":2222")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Env != "development" {
		t.Errorf("Env = %q, want default development", cfg.Env)
	}
	if cfg.ServerAddr != ":8000" {
		t.Errorf("ServerAddr = %q, want default :8000", cfg.ServerAddr)
	}
}

func TestLoadMissingExplicitFile(t *testing.T) {
	t.Chdir(t.TempDir())

	if _, err := Load(filepath.Join(t.TempDir(), "missing.env")); err == nil {
		t.Fatal("Load: expected error for missing explicit file")
	}
}

func TestLoadMalformedFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	path := writeFile(t, dir, "bad.env", "SERVER_ADDR=\"unterminated\n")
	if _, err := Load(path); err == nil {
		t.Fatal("Load: expected error for malformed dotenv file")
	}
}

func TestLoadInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	path := writeFile(t, dir, "bad.env", "SERVER_ADDR=localhost\n")
	if _, err := Load(path); err == nil {
		t.Fatal("Load: expected error for addr without port")
	}
}

func TestValidateDatabaseURL(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		wantErr bool
	}{
		{name: "postgres scheme", rawURL: "postgres://user:pass@127.0.0.1:5432/db?sslmode=disable"},
		{name: "postgresql scheme", rawURL: "postgresql://user:pass@127.0.0.1:5432/db"},
		{name: "empty", rawURL: "", wantErr: true},
		{name: "wrong scheme", rawURL: "http://127.0.0.1:5432/db", wantErr: true},
		{name: "missing host", rawURL: "postgres:///db", wantErr: true},
		{name: "malformed", rawURL: "postgres://user:pass@127.0.0.1:badport/db", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{
				Env:         "test",
				ServerAddr:  ":8000",
				DatabaseURL: tt.rawURL,
			}
			err := cfg.Validate()
			if tt.wantErr && err == nil {
				t.Fatal("Validate: expected error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("Validate: unexpected error: %v", err)
			}
		})
	}
}
