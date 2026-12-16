// Package config loads runtime configuration from environment variables.
// A local ".env" file in the current working directory is loaded for
// development convenience; process environment variables always take
// precedence over values found in the file.
package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings for user-api.
type Config struct {
	AppEnv string

	DatabaseURL string
	Port        string

	UserJWTSecret       string
	PublicBaseURL       string
	FrontendBaseURL     string
	AssetSigningSecret  string
	ConfigEncryptionKey string
	InternalAPIToken    string

	ResendAPIKey             string
	MailFrom                 string
	EmailVerificationTTL     time.Duration
	PasswordResetTTL         time.Duration
	APIKeyRateLimitPerMinute int
	AuthRateLimitPerMinute   int
	WorkerEnabled            bool
	WorkerPoll               time.Duration
	TaskPollInterval         time.Duration
	TaskMaxPollAttempts      int
	AdminEmail               string
	AdminPassword            string

	StorageDriver   string
	LocalStorageDir string
	S3Endpoint      string
	S3AccessKey     string
	S3SecretKey     string
	S3Bucket        string
	S3UseSSL        bool
}

// Load reads configuration from the process environment, first loading
// values from a local .env file for any keys that are not already set.
func Load() *Config {
	loadDotEnv(".env")
	return &Config{
		AppEnv:      env("APP_ENV", "development"),
		DatabaseURL: env("DATABASE_URL", "postgres://mlrunai:mlrunai@localhost:5432/mlrunai?sslmode=disable"),
		Port:        env("USER_API_PORT", "8080"),

		UserJWTSecret:       env("USER_JWT_SECRET", "dev-user-jwt-secret-change-me"),
		PublicBaseURL:       strings.TrimRight(env("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		FrontendBaseURL:     strings.TrimRight(env("FRONTEND_BASE_URL", "http://localhost:5173"), "/"),
		AssetSigningSecret:  env("ASSET_SIGNING_SECRET", "dev-asset-signing-secret-change-me"),
		ConfigEncryptionKey: env("CONFIG_ENCRYPTION_KEY", "dev-config-encryption-key-change-me"),
		InternalAPIToken:    env("INTERNAL_API_TOKEN", "dev-internal-token-change-me"),

		ResendAPIKey:             env("RESEND_API_KEY", ""),
		MailFrom:                 env("MAIL_FROM", "MLRun AI <no-reply@mlrunai.local>"),
		EmailVerificationTTL:     time.Duration(envInt("EMAIL_VERIFICATION_TTL_MINUTES", 15)) * time.Minute,
		PasswordResetTTL:         time.Duration(envInt("PASSWORD_RESET_TTL_MINUTES", 30)) * time.Minute,
		APIKeyRateLimitPerMinute: envInt("API_KEY_RATE_LIMIT_PER_MINUTE", 120),
		AuthRateLimitPerMinute:   envInt("AUTH_RATE_LIMIT_PER_MINUTE", 30),
		WorkerEnabled:            envBool("WORKER_ENABLED", true),
		WorkerPoll:               time.Duration(envInt("WORKER_POLL_MS", 500)) * time.Millisecond,
		TaskPollInterval:         time.Duration(envInt("TASK_POLL_INTERVAL_SECONDS", 5)) * time.Second,
		TaskMaxPollAttempts:      envInt("TASK_MAX_POLL_ATTEMPTS", 60),
		AdminEmail:               env("ADMIN_EMAIL", ""),
		AdminPassword:            env("ADMIN_PASSWORD", ""),

		StorageDriver:   strings.ToLower(env("STORAGE_DRIVER", "local")),
		LocalStorageDir: env("LOCAL_STORAGE_DIR", "./data/storage"),
		S3Endpoint:      env("S3_ENDPOINT", "localhost:9000"),
		S3AccessKey:     env("S3_ACCESS_KEY", "minioadmin"),
		S3SecretKey:     env("S3_SECRET_KEY", "minioadmin"),
		S3Bucket:        env("S3_BUCKET", "mlrunai"),
		S3UseSSL:        envBool("S3_USE_SSL", false),
	}
}

// WorkerDisabledByEnv reports whether the DISABLE_WORKER environment flag is set.
// It allows operators (and tests) to run the API without the background worker.
func WorkerDisabledByEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("DISABLE_WORKER")))
	return v == "1" || v == "true" || v == "yes"
}

// IsDevMode reports whether development-only response fields (such as
// verification codes) should be returned. Codes are only exposed when the app
// is not running in production and no real mail provider is configured.
func (c *Config) IsDevMode() bool {
	return c.AppEnv != "production" && c.ResendAPIKey == ""
}

// loadDotEnv parses a .env file and sets any keys not already present in the
// process environment.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		// Strip surrounding quotes if present.
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return def
}
