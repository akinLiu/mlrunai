package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"APP_ENV", "DATABASE_URL", "ADMIN_API_PORT", "ADMIN_JWT_SECRET",
		"CONFIG_ENCRYPTION_KEY", "INTERNAL_API_TOKEN", "USER_API_INTERNAL_URL",
		"FRONTEND_BASE_URL",
	} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
}

func writeDotEnv(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	return path
}

func TestLoadFromFileWithDefaults(t *testing.T) {
	clearEnv(t)
	path := writeDotEnv(t, strings.Join([]string{
		"# comment line",
		"",
		"export APP_ENV=production",
		"DATABASE_URL=postgres://u:p@localhost:5432/db?sslmode=disable",
		`ADMIN_JWT_SECRET="secret-with-quotes"`,
		"CONFIG_ENCRYPTION_KEY='enc-key'",
		"INTERNAL_API_TOKEN=tok",
		"# trailing comment",
	}, "\n"))

	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.AppEnv != "production" {
		t.Errorf("AppEnv = %q, want production", cfg.AppEnv)
	}
	if cfg.Port != DefaultPort {
		t.Errorf("Port = %q, want %q", cfg.Port, DefaultPort)
	}
	if cfg.AdminJWTSecret != "secret-with-quotes" {
		t.Errorf("AdminJWTSecret = %q", cfg.AdminJWTSecret)
	}
	if cfg.ConfigEncryptionKey != "enc-key" {
		t.Errorf("ConfigEncryptionKey = %q", cfg.ConfigEncryptionKey)
	}
	if cfg.UserAPIInternalURL != DefaultUserAPIInternalURL {
		t.Errorf("UserAPIInternalURL = %q, want %q", cfg.UserAPIInternalURL, DefaultUserAPIInternalURL)
	}
	if cfg.FrontendBaseURL != DefaultFrontendBaseURL {
		t.Errorf("FrontendBaseURL = %q, want %q", cfg.FrontendBaseURL, DefaultFrontendBaseURL)
	}
}

func TestLoadFromEnvOverridesFile(t *testing.T) {
	clearEnv(t)
	path := writeDotEnv(t, strings.Join([]string{
		"DATABASE_URL=postgres://file/db",
		"ADMIN_JWT_SECRET=file-secret",
		"CONFIG_ENCRYPTION_KEY=file-enc",
		"INTERNAL_API_TOKEN=file-tok",
		"ADMIN_API_PORT=9999",
		"USER_API_INTERNAL_URL=http://file-user-api:8080/",
		"FRONTEND_BASE_URL=http://localhost:5173/",
	}, "\n"))
	t.Setenv("DATABASE_URL", "postgres://env/db")
	t.Setenv("ADMIN_JWT_SECRET", "env-secret")
	t.Setenv("ADMIN_API_PORT", "18081")
	t.Setenv("FRONTEND_BASE_URL", "http://admin.example.com/")

	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.DatabaseURL != "postgres://env/db" {
		t.Errorf("DatabaseURL = %q, want env value", cfg.DatabaseURL)
	}
	if cfg.AdminJWTSecret != "env-secret" {
		t.Errorf("AdminJWTSecret = %q, want env value", cfg.AdminJWTSecret)
	}
	if cfg.ConfigEncryptionKey != "file-enc" {
		t.Errorf("ConfigEncryptionKey = %q, want file value", cfg.ConfigEncryptionKey)
	}
	if cfg.Port != "18081" {
		t.Errorf("Port = %q, want 18081", cfg.Port)
	}
	if cfg.UserAPIInternalURL != "http://file-user-api:8080" {
		t.Errorf("UserAPIInternalURL = %q, trailing slash not trimmed", cfg.UserAPIInternalURL)
	}
	if cfg.FrontendBaseURL != "http://admin.example.com" {
		t.Errorf("FrontendBaseURL = %q, trailing slash not trimmed", cfg.FrontendBaseURL)
	}
}

func TestLoadMissingFileStillUsesEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("DATABASE_URL", "postgres://env/db")
	t.Setenv("ADMIN_JWT_SECRET", "s")
	t.Setenv("CONFIG_ENCRYPTION_KEY", "k")
	t.Setenv("INTERNAL_API_TOKEN", "t")

	cfg, err := LoadFrom(filepath.Join(t.TempDir(), "does-not-exist.env"))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.Port != DefaultPort || cfg.AppEnv != DefaultAppEnv {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadMissingRequired(t *testing.T) {
	clearEnv(t)
	_, err := LoadFrom(filepath.Join(t.TempDir(), "missing.env"))
	if err == nil {
		t.Fatal("expected error for missing required configuration")
	}
	for _, key := range []string{"DATABASE_URL", "ADMIN_JWT_SECRET", "CONFIG_ENCRYPTION_KEY", "INTERNAL_API_TOKEN"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error %q does not mention %s", err.Error(), key)
		}
	}
}

func TestLoadRejectsInvalidPort(t *testing.T) {
	clearEnv(t)
	t.Setenv("DATABASE_URL", "postgres://env/db")
	t.Setenv("ADMIN_JWT_SECRET", "s")
	t.Setenv("CONFIG_ENCRYPTION_KEY", "k")
	t.Setenv("INTERNAL_API_TOKEN", "t")
	t.Setenv("ADMIN_API_PORT", "not-a-port")

	if _, err := LoadFrom(""); err == nil {
		t.Fatal("expected error for invalid port")
	}
}
