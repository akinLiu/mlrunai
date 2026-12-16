package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/mailer"
)

// Settings are the platform settings consumed by user-api. Defaults mirror the
// seeded values in migrations/002_seed.sql.
type Settings struct {
	RegistrationEnabled         bool
	MaxUploadMB                 int
	DefaultStorageQuotaMB       int
	MaxConcurrentTasksPerUser   int
	MaxConcurrentTasksPerAPIKey int
	AssetRetentionDays          int
	PlatformName                string
	Announcement                string
}

// DefaultSettings returns the seeded defaults.
func DefaultSettings() Settings {
	return Settings{
		RegistrationEnabled:         true,
		MaxUploadMB:                 50,
		DefaultStorageQuotaMB:       10240,
		MaxConcurrentTasksPerUser:   4,
		MaxConcurrentTasksPerAPIKey: 2,
		AssetRetentionDays:          15,
		PlatformName:                "MLRun AI",
		Announcement:                "",
	}
}

// LoadSettings reads the settings table and applies typed defaults from
// DefaultSettings for any missing or malformed value.
func LoadSettings(ctx context.Context, q database.DBTX) (Settings, error) {
	out := DefaultSettings()
	rows, err := q.Query(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			return out, err
		}
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			continue
		}
		switch key {
		case "registration_enabled":
			var v bool
			if json.Unmarshal(raw, &v) == nil {
				out.RegistrationEnabled = v
			}
		case "max_upload_mb":
			if v, ok := decodeInt(raw); ok && v > 0 {
				out.MaxUploadMB = v
			}
		case "default_storage_quota_mb":
			if v, ok := decodeInt(raw); ok && v >= 0 {
				out.DefaultStorageQuotaMB = v
			}
		case "max_concurrent_tasks_per_user":
			if v, ok := decodeInt(raw); ok && v > 0 {
				out.MaxConcurrentTasksPerUser = v
			}
		case "max_concurrent_tasks_per_api_key":
			if v, ok := decodeInt(raw); ok && v > 0 {
				out.MaxConcurrentTasksPerAPIKey = v
			}
		case "asset_retention_days":
			if v, ok := decodeInt(raw); ok && v > 0 {
				out.AssetRetentionDays = v
			}
		case "platform_name":
			var v string
			if json.Unmarshal(raw, &v) == nil {
				out.PlatformName = v
			}
		case "announcement":
			var v string
			if json.Unmarshal(raw, &v) == nil {
				out.Announcement = v
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, nil
}

func decodeInt(raw []byte) (int, bool) {
	var n json.Number
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&n); err != nil {
		return 0, false
	}
	v, err := n.Int64()
	if err != nil {
		// Accept integral floats such as 50.0.
		f, ferr := n.Float64()
		if ferr != nil || f != float64(int64(f)) {
			return 0, false
		}
		return int(f), true
	}
	return int(v), true
}

// Settings loads platform settings from the database.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	return LoadSettings(ctx, s.Pool)
}

// UpdateSetting is a helper used by tests to adjust a single setting value.
func (s *Service) UpdateSetting(ctx context.Context, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ($1, $2::jsonb, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, string(b))
	return err
}

// SendEmail sends a transactional email and logs failures without returning
// them, so that auth flows are not broken by a mail provider outage.
func (s *Service) sendEmail(ctx context.Context, to, subject, html, text string) {
	if s.Mail == nil {
		return
	}
	if err := s.Mail.Send(ctx, mailer.Message{To: to, Subject: subject, HTML: html, Text: text}); err != nil {
		s.Logger.Printf("email send failed to=%s subject=%q: %v", maskEmail(to), subject, err)
	}
}

func maskEmail(email string) string {
	at := strings.IndexByte(email, '@')
	if at <= 1 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}

// validation wraps a plain error as a VALIDATION_ERROR unless it already is an
// application error.
func validation(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := apperr.As(err); ok {
		return err
	}
	return apperr.Validation(err.Error())
}
