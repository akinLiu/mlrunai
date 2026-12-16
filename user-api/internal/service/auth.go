package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/secure"
)

const (
	kindVerifyEmail   = "verify_email"
	kindResetPassword = "reset_password"

	resendVerificationInterval = 60 * time.Second
)

var (
	emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	// A bcrypt hash used to equalize timing when a login email does not exist.
	dummyPasswordHash, _ = secure.HashPassword("dummy-password-for-timing-1")
)

// NormalizeEmail lowercases and trims an email address and validates its shape.
func NormalizeEmail(raw string) (string, error) {
	e := strings.ToLower(strings.TrimSpace(raw))
	if len(e) < 3 || len(e) > 254 || !emailRe.MatchString(e) {
		return "", apperr.Validation("A valid email address is required")
	}
	return e, nil
}

func (s *Service) createEmailToken(ctx context.Context, q database.DBTX, userID, kind string, ttl time.Duration) (string, error) {
	code, err := secure.GenerateVerificationCode()
	if err != nil {
		return "", err
	}
	expires := s.now().Add(ttl)
	if _, err := q.Exec(ctx,
		`INSERT INTO email_tokens (user_id, kind, code_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		userID, kind, secure.SHA256Hex(code), expires); err != nil {
		return "", err
	}
	return code, nil
}

// consumeEmailToken validates the most recent unconsumed code of the given
// kind for a user and marks it consumed. Must be called inside a transaction.
func (s *Service) consumeEmailToken(ctx context.Context, tx pgx.Tx, userID, kind, code string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return apperr.InvalidCode()
	}
	var (
		id         string
		codeHash   string
		expiresAt  time.Time
		consumedAt *time.Time
	)
	err := tx.QueryRow(ctx, `
		SELECT id::text, code_hash, expires_at, consumed_at
		FROM email_tokens
		WHERE user_id = $1 AND kind = $2
		ORDER BY created_at DESC, id DESC
		LIMIT 1
		FOR UPDATE`, userID, kind).Scan(&id, &codeHash, &expiresAt, &consumedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.InvalidCode()
	}
	if err != nil {
		return err
	}
	if consumedAt != nil {
		return apperr.InvalidCode()
	}
	provided := secure.SHA256Hex(code)
	if subtle.ConstantTimeCompare([]byte(provided), []byte(codeHash)) != 1 {
		return apperr.InvalidCode()
	}
	if !s.now().Before(expiresAt) {
		return apperr.CodeExpired()
	}
	_, err = tx.Exec(ctx, `UPDATE email_tokens SET consumed_at = now() WHERE id = $1`, id)
	return err
}

// EnsureDefaultProject returns the user's default project id, creating the
// project if it does not exist.
func (s *Service) EnsureDefaultProject(ctx context.Context, q database.DBTX, userID string) (string, error) {
	var id string
	err := q.QueryRow(ctx,
		`SELECT id::text FROM projects WHERE user_id = $1 AND is_default LIMIT 1`, userID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	err = q.QueryRow(ctx, `
		INSERT INTO projects (user_id, name, description, is_default, status)
		VALUES ($1, $2, '', true, 'active')
		RETURNING id::text`, userID, DefaultProjectName).Scan(&id)
	if err != nil {
		if database.IsUniqueViolation(err, "projects_default_uidx") {
			var existing string
			if qerr := q.QueryRow(ctx,
				`SELECT id::text FROM projects WHERE user_id = $1 AND is_default`, userID).Scan(&existing); qerr != nil {
				return "", qerr
			}
			return existing, nil
		}
		return "", err
	}
	return id, nil
}

// Register creates a new user, wallet, default project and email verification
// token.
func (s *Service) Register(ctx context.Context, rawEmail, password, name string) (User, *string, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return User{}, nil, err
	}
	if !settings.RegistrationEnabled {
		return User{}, nil, apperr.RegistrationDisabled()
	}
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return User{}, nil, err
	}
	if err := secure.ValidatePassword(password); err != nil {
		return User{}, nil, apperr.Validation(err.Error())
	}
	name = strings.TrimSpace(name)
	if len(name) > 100 {
		return User{}, nil, apperr.Validation("Name must be at most 100 characters")
	}
	hash, err := secure.HashPassword(password)
	if err != nil {
		return User{}, nil, err
	}

	var (
		user User
		code string
	)
	err = database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM users WHERE lower(email) = $1)`, email).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return apperr.EmailTaken()
		}
		u, err := scanUser(tx.QueryRow(ctx, `
			INSERT INTO users (email, password_hash, name, role, status)
			VALUES ($1, $2, $3, 'user', 'active')
			RETURNING `+userColumns, email, hash, name))
		if err != nil {
			if database.IsUniqueViolation(err, "users_email_lower_uidx") {
				return apperr.EmailTaken()
			}
			return err
		}
		user = u
		if _, err := tx.Exec(ctx, `INSERT INTO wallets (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, user.ID); err != nil {
			return err
		}
		if _, err := s.EnsureDefaultProject(ctx, tx, user.ID); err != nil {
			return err
		}
		code, err = s.createEmailToken(ctx, tx, user.ID, kindVerifyEmail, s.Cfg.EmailVerificationTTL)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return User{}, nil, err
	}

	subject := "Verify your email — MLRun AI"
	text := fmt.Sprintf("Your MLRun AI verification code is: %s\n\nThis code expires in %d minutes.",
		code, int(s.Cfg.EmailVerificationTTL.Minutes()))
	html := fmt.Sprintf("<p>Your MLRun AI verification code is:</p><p style=\"font-size:24px;font-weight:bold;letter-spacing:4px\">%s</p><p>This code expires in %d minutes.</p>",
		code, int(s.Cfg.EmailVerificationTTL.Minutes()))
	s.sendEmail(ctx, email, subject, html, text)

	var devCode *string
	if s.Cfg.IsDevMode() {
		devCode = &code
	}
	return user, devCode, nil
}

// VerifyEmail consumes a verification code and marks the account verified.
func (s *Service) VerifyEmail(ctx context.Context, rawEmail, code string) error {
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE lower(email) = $1`, email).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.InvalidCode()
		}
		if err != nil {
			return err
		}
		if err := s.consumeEmailToken(ctx, tx, userID, kindVerifyEmail, code); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE users
			SET email_verified_at = COALESCE(email_verified_at, now()), updated_at = now()
			WHERE id = $1`, userID)
		return err
	})
}

// ResendVerification issues a new verification code for an unverified account.
// Unknown or already-verified emails are silently ignored (sent=true).
func (s *Service) ResendVerification(ctx context.Context, rawEmail string) (*string, error) {
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return nil, err
	}
	var (
		userID   string
		verified *time.Time
	)
	err = s.Pool.QueryRow(ctx,
		`SELECT id::text, email_verified_at FROM users WHERE lower(email) = $1`, email).Scan(&userID, &verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if verified != nil {
		return nil, nil
	}
	var tooSoon bool
	err = s.Pool.QueryRow(ctx, `
		SELECT created_at + interval '60 seconds' > now()
		FROM email_tokens
		WHERE user_id = $1 AND kind = $2
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, userID, kindVerifyEmail).Scan(&tooSoon)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if tooSoon {
		return nil, apperr.TooManyRequests("Please wait 60 seconds before requesting another verification code")
	}
	code, err := s.createEmailToken(ctx, s.Pool, userID, kindVerifyEmail, s.Cfg.EmailVerificationTTL)
	if err != nil {
		return nil, err
	}
	subject := "Verify your email — MLRun AI"
	text := fmt.Sprintf("Your MLRun AI verification code is: %s\n\nThis code expires in %d minutes.",
		code, int(s.Cfg.EmailVerificationTTL.Minutes()))
	html := fmt.Sprintf("<p>Your MLRun AI verification code is:</p><p style=\"font-size:24px;font-weight:bold;letter-spacing:4px\">%s</p>",
		code)
	s.sendEmail(ctx, email, subject, html, text)
	if s.Cfg.IsDevMode() {
		return &code, nil
	}
	return nil, nil
}

// Login authenticates a verified, active user and returns a signed JWT.
func (s *Service) Login(ctx context.Context, rawEmail, password string) (string, User, error) {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	var (
		user         User
		passwordHash string
	)
	err := s.Pool.QueryRow(ctx,
		`SELECT `+userColumns+`, password_hash FROM users WHERE lower(email) = $1`, email).
		Scan(&user.ID, &user.Email, &user.Name, &user.Role, &user.Status,
			&user.EmailVerifiedAt, &user.CreatedAt, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		// Equalize timing with a dummy bcrypt comparison.
		secure.CheckPassword(dummyPasswordHash, password)
		return "", User{}, apperr.InvalidCredentials()
	}
	if err != nil {
		return "", User{}, err
	}
	user.EmailVerifiedAt = utcPtr(user.EmailVerifiedAt)
	user.CreatedAt = utc(user.CreatedAt)
	if !secure.CheckPassword(passwordHash, password) {
		return "", User{}, apperr.InvalidCredentials()
	}
	if user.Status != "active" {
		return "", User{}, apperr.AccountDisabled()
	}
	if user.EmailVerifiedAt == nil {
		return "", User{}, apperr.EmailNotVerified()
	}
	token, err := s.JWT.Generate(user.ID, user.Email, user.Role)
	if err != nil {
		return "", User{}, err
	}
	return token, user, nil
}

// ForgotPassword creates a password reset code if the account exists. Unknown
// emails return no code and no error.
func (s *Service) ForgotPassword(ctx context.Context, rawEmail string) (*string, error) {
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return nil, err
	}
	var userID string
	err = s.Pool.QueryRow(ctx, `SELECT id::text FROM users WHERE lower(email) = $1`, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	code, err := s.createEmailToken(ctx, s.Pool, userID, kindResetPassword, s.Cfg.PasswordResetTTL)
	if err != nil {
		return nil, err
	}
	subject := "Reset your password — MLRun AI"
	text := fmt.Sprintf("Your MLRun AI password reset code is: %s\n\nThis code expires in %d minutes. If you did not request a password reset you can ignore this email.",
		code, int(s.Cfg.PasswordResetTTL.Minutes()))
	html := fmt.Sprintf("<p>Your MLRun AI password reset code is:</p><p style=\"font-size:24px;font-weight:bold;letter-spacing:4px\">%s</p><p>This code expires in %d minutes.</p>",
		code, int(s.Cfg.PasswordResetTTL.Minutes()))
	s.sendEmail(ctx, email, subject, html, text)
	if s.Cfg.IsDevMode() {
		return &code, nil
	}
	return nil, nil
}

// ResetPassword verifies a reset code and sets a new password.
func (s *Service) ResetPassword(ctx context.Context, rawEmail, code, newPassword string) error {
	if err := secure.ValidatePassword(newPassword); err != nil {
		return apperr.Validation(err.Error())
	}
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return err
	}
	hash, err := secure.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE lower(email) = $1`, email).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.InvalidCode()
		}
		if err != nil {
			return err
		}
		if err := s.consumeEmailToken(ctx, tx, userID, kindResetPassword, code); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, userID, hash)
		return err
	})
}

// BootstrapAdmin creates a verified super_admin (with wallet and default
// project) on startup when ADMIN_EMAIL/ADMIN_PASSWORD are configured and no
// super_admin exists yet. It is safe to call repeatedly.
func (s *Service) BootstrapAdmin(ctx context.Context) error {
	email := strings.ToLower(strings.TrimSpace(s.Cfg.AdminEmail))
	password := s.Cfg.AdminPassword
	if email == "" || password == "" {
		return nil
	}
	hash, err := secure.HashPassword(password)
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var superCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 'super_admin'`).Scan(&superCount); err != nil {
			return err
		}
		if superCount > 0 {
			return nil
		}
		var emailExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE lower(email) = $1)`, email).Scan(&emailExists); err != nil {
			return err
		}
		if emailExists {
			s.Logger.Printf("bootstrap: no super_admin exists but email %s is already registered with another role; skipping", email)
			return nil
		}
		user, err := scanUser(tx.QueryRow(ctx, `
			INSERT INTO users (email, password_hash, name, role, status, email_verified_at)
			VALUES ($1, $2, 'Administrator', 'super_admin', 'active', now())
			RETURNING `+userColumns, email, hash))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wallets (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, user.ID); err != nil {
			return err
		}
		if _, err := s.EnsureDefaultProject(ctx, tx, user.ID); err != nil {
			return err
		}
		s.Logger.Printf("bootstrap: created super_admin %s", email)
		return nil
	})
}
