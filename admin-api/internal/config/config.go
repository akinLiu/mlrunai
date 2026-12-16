// Package config loads admin-api configuration from the process environment,
// falling back to an optional .env file in the current working directory.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	// DefaultAppEnv is used when APP_ENV is not configured.
	DefaultAppEnv = "development"
	// DefaultPort is the default listen port for admin-api.
	DefaultPort = "8081"
	// DefaultUserAPIInternalURL is the default base URL of the user-api internal API.
	DefaultUserAPIInternalURL = "http://localhost:8080"
	// DefaultFrontendBaseURL is the default admin-web origin allowed by CORS.
	DefaultFrontendBaseURL = "http://localhost:5174"
)

// Config holds all runtime configuration for admin-api.
type Config struct {
	AppEnv              string
	DatabaseURL         string
	Port                string
	AdminJWTSecret      string
	ConfigEncryptionKey string
	InternalAPIToken    string
	UserAPIInternalURL  string
	FrontendBaseURL     string
}

// Load reads configuration using the ".env" file in the current working directory
// as a fallback source. Process environment variables always take precedence.
func Load() (*Config, error) {
	return LoadFrom(".env")
}

// LoadFrom is like Load but reads the given dotenv path. A missing file is not
// an error; process environment variables always take precedence over file values.
func LoadFrom(dotenvPath string) (*Config, error) {
	fileVals := map[string]string{}
	if dotenvPath != "" {
		vals, err := parseDotEnv(dotenvPath)
		switch {
		case err == nil:
			fileVals = vals
		case errors.Is(err, os.ErrNotExist):
			// optional file
		default:
			return nil, fmt.Errorf("read %s: %w", dotenvPath, err)
		}
	}

	get := func(key, def string) string {
		if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		if v, ok := fileVals[key]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return def
	}

	cfg := &Config{
		AppEnv:              get("APP_ENV", DefaultAppEnv),
		DatabaseURL:         get("DATABASE_URL", ""),
		Port:                get("ADMIN_API_PORT", DefaultPort),
		AdminJWTSecret:      get("ADMIN_JWT_SECRET", ""),
		ConfigEncryptionKey: get("CONFIG_ENCRYPTION_KEY", ""),
		InternalAPIToken:    get("INTERNAL_API_TOKEN", ""),
		UserAPIInternalURL:  get("USER_API_INTERNAL_URL", DefaultUserAPIInternalURL),
		FrontendBaseURL:     get("FRONTEND_BASE_URL", DefaultFrontendBaseURL),
	}

	var missing []string
	for _, req := range []struct{ key, val string }{
		{"DATABASE_URL", cfg.DatabaseURL},
		{"ADMIN_JWT_SECRET", cfg.AdminJWTSecret},
		{"CONFIG_ENCRYPTION_KEY", cfg.ConfigEncryptionKey},
		{"INTERNAL_API_TOKEN", cfg.InternalAPIToken},
	} {
		if req.val == "" {
			missing = append(missing, req.key)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}

	port, err := strconv.Atoi(cfg.Port)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("ADMIN_API_PORT must be a port number between 1 and 65535 (got %q)", cfg.Port)
	}

	if cfg.UserAPIInternalURL == "" {
		cfg.UserAPIInternalURL = DefaultUserAPIInternalURL
	}
	cfg.UserAPIInternalURL = strings.TrimRight(cfg.UserAPIInternalURL, "/")
	cfg.FrontendBaseURL = strings.TrimRight(cfg.FrontendBaseURL, "/")

	return cfg, nil
}

// parseDotEnv parses a minimal KEY=VALUE dotenv file. Blank lines and lines
// starting with '#' are ignored; an optional "export " prefix and matching
// surrounding single or double quotes are stripped from values.
func parseDotEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	vals := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if key != "" {
			vals[key] = val
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return vals, nil
}
