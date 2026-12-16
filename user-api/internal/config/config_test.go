package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// snapshotEnv returns the current environment as a set of keys.
func snapshotEnv() map[string]bool {
	out := map[string]bool{}
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			out[kv[:i]] = true
		}
	}
	return out
}

func TestLoadDotEnvPrecedence(t *testing.T) {
	before := snapshotEnv()
	dir := t.TempDir()
	envContent := "" +
		"# comment line\n" +
		"APP_ENV=from-file\n" +
		"USER_API_PORT=9191\n" +
		"WORKER_ENABLED=false\n" +
		"TASK_POLL_INTERVAL_SECONDS=7\n" +
		"TASK_MAX_POLL_ATTEMPTS=9\n" +
		"API_KEY_RATE_LIMIT_PER_MINUTE=77\n" +
		"AUTH_RATE_LIMIT_PER_MINUTE=11\n" +
		"STORAGE_DRIVER=s3\n" +
		"S3_USE_SSL=true\n" +
		"QUOTED_VALUE=\"hello world\"\n" +
		"export EXPORTED_KEY=exported\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() {
		_ = os.Chdir(oldwd)
		// Clean up variables set by loadDotEnv so other tests see a clean env.
		for _, kv := range os.Environ() {
			key := kv
			if i := strings.IndexByte(kv, '='); i > 0 {
				key = kv[:i]
			}
			switch key {
			case "APP_ENV", "USER_API_PORT", "WORKER_ENABLED", "TASK_POLL_INTERVAL_SECONDS",
				"TASK_MAX_POLL_ATTEMPTS", "API_KEY_RATE_LIMIT_PER_MINUTE", "AUTH_RATE_LIMIT_PER_MINUTE",
				"STORAGE_DRIVER", "S3_USE_SSL", "QUOTED_VALUE", "EXPORTED_KEY":
				if !before[key] {
					_ = os.Unsetenv(key)
				}
			}
		}
	}()
	// Process env must win over .env.
	t.Setenv("APP_ENV", "from-env")

	cfg := Load()
	if cfg.AppEnv != "from-env" {
		t.Fatalf("AppEnv = %q, want from-env (process env wins)", cfg.AppEnv)
	}
	if cfg.Port != "9191" {
		t.Fatalf("Port = %q, want 9191", cfg.Port)
	}
	if cfg.WorkerEnabled {
		t.Fatalf("WorkerEnabled = true, want false from .env")
	}
	if cfg.TaskPollInterval != 7*time.Second {
		t.Fatalf("TaskPollInterval = %s", cfg.TaskPollInterval)
	}
	if cfg.TaskMaxPollAttempts != 9 {
		t.Fatalf("TaskMaxPollAttempts = %d", cfg.TaskMaxPollAttempts)
	}
	if cfg.APIKeyRateLimitPerMinute != 77 || cfg.AuthRateLimitPerMinute != 11 {
		t.Fatalf("rate limits = %d/%d", cfg.APIKeyRateLimitPerMinute, cfg.AuthRateLimitPerMinute)
	}
	if cfg.StorageDriver != "s3" {
		t.Fatalf("StorageDriver = %q", cfg.StorageDriver)
	}
	if !cfg.S3UseSSL {
		t.Fatalf("S3UseSSL = false, want true")
	}
	if os.Getenv("QUOTED_VALUE") != "hello world" {
		t.Fatalf("quoted .env value = %q", os.Getenv("QUOTED_VALUE"))
	}
	if os.Getenv("EXPORTED_KEY") != "exported" {
		t.Fatalf("export-prefixed .env value = %q", os.Getenv("EXPORTED_KEY"))
	}
}

func TestDefaultsAndHelpers(t *testing.T) {
	dir := t.TempDir()
	oldwd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(oldwd) }()

	// Ensure keys that could leak from the real environment are cleared.
	for _, k := range []string{"APP_ENV", "WORKER_ENABLED", "RESEND_API_KEY", "USER_API_PORT",
		"TASK_POLL_INTERVAL_SECONDS", "TASK_MAX_POLL_ATTEMPTS", "DISABLE_WORKER", "EMAIL_VERIFICATION_TTL_MINUTES"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	cfg := Load()
	if cfg.AppEnv != "development" || cfg.Port != "8080" {
		t.Fatalf("defaults: env=%q port=%q", cfg.AppEnv, cfg.Port)
	}
	if !cfg.WorkerEnabled {
		t.Fatal("WorkerEnabled default should be true")
	}
	if cfg.WorkerPoll != 500*time.Millisecond {
		t.Fatalf("WorkerPoll default = %s", cfg.WorkerPoll)
	}
	if cfg.TaskPollInterval != 5*time.Second || cfg.TaskMaxPollAttempts != 60 {
		t.Fatalf("task poll defaults = %s/%d", cfg.TaskPollInterval, cfg.TaskMaxPollAttempts)
	}
	if cfg.EmailVerificationTTL != 15*time.Minute || cfg.PasswordResetTTL != 30*time.Minute {
		t.Fatalf("ttl defaults = %s/%s", cfg.EmailVerificationTTL, cfg.PasswordResetTTL)
	}
	if cfg.AuthRateLimitPerMinute != 30 || cfg.APIKeyRateLimitPerMinute != 120 {
		t.Fatalf("rate defaults = %d/%d", cfg.AuthRateLimitPerMinute, cfg.APIKeyRateLimitPerMinute)
	}
	if cfg.StorageDriver != "local" || cfg.LocalStorageDir != "./data/storage" {
		t.Fatalf("storage defaults = %q/%q", cfg.StorageDriver, cfg.LocalStorageDir)
	}
	if cfg.TaskPollInterval.String() != "5s" {
		t.Fatalf("unexpected interval formatting")
	}

	// IsDevMode matrix.
	if !(&Config{AppEnv: "development"}).IsDevMode() {
		t.Fatal("development without resend key should be dev mode")
	}
	if (&Config{AppEnv: "production"}).IsDevMode() {
		t.Fatal("production must not be dev mode")
	}
	if (&Config{AppEnv: "development", ResendAPIKey: "re_key"}).IsDevMode() {
		t.Fatal("dev mode must be off when RESEND_API_KEY is set")
	}

	// WorkerDisabledByEnv.
	if WorkerDisabledByEnv() {
		t.Fatal("DISABLE_WORKER unset should be false")
	}
	for _, v := range []string{"1", "true", "TRUE", "yes"} {
		t.Setenv("DISABLE_WORKER", v)
		if !WorkerDisabledByEnv() {
			t.Fatalf("DISABLE_WORKER=%q should disable worker", v)
		}
	}
	for _, v := range []string{"0", "false", "no", ""} {
		t.Setenv("DISABLE_WORKER", v)
		if WorkerDisabledByEnv() {
			t.Fatalf("DISABLE_WORKER=%q should not disable worker", v)
		}
	}
}
