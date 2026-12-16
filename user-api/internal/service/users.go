package service

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
)

// UpdateProfile updates the user's display name.
func (s *Service) UpdateProfile(ctx context.Context, userID, name string) (User, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return User{}, apperr.Validation("name is required")
	}
	if len(name) > 100 {
		return User{}, apperr.Validation("Name must be at most 100 characters")
	}
	u, err := scanUser(s.Pool.QueryRow(ctx, `
		UPDATE users SET name = $2, updated_at = now()
		WHERE id = $1
		RETURNING `+userColumns, userID, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, notFound("user")
	}
	return u, err
}

// UpdateUserStatus sets a user's status (active|disabled) from the internal
// API. Disabling a super_admin is forbidden.
func (s *Service) UpdateUserStatus(ctx context.Context, userID, status string) (User, error) {
	if status != "active" && status != "disabled" {
		return User{}, apperr.Validation("status must be active or disabled")
	}
	if _, err := uuid.Parse(userID); err != nil {
		return User{}, notFound("user")
	}
	var u User
	err := database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var role string
		err := tx.QueryRow(ctx, `SELECT role FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("user")
		}
		if err != nil {
			return err
		}
		if status == "disabled" && role == "super_admin" {
			return apperr.ForbiddenTarget("Cannot disable a super_admin account")
		}
		u, err = scanUser(tx.QueryRow(ctx, `
			UPDATE users SET status = $2, updated_at = now()
			WHERE id = $1
			RETURNING `+userColumns, userID, status))
		return err
	})
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// UpdateUserRole changes a user's role (user|admin|super_admin) from the
// internal API. Demoting the last super_admin is rejected.
func (s *Service) UpdateUserRole(ctx context.Context, userID, role string) (User, error) {
	switch role {
	case "user", "admin", "super_admin":
	default:
		return User{}, apperr.Validation("role must be user, admin or super_admin")
	}
	if _, err := uuid.Parse(userID); err != nil {
		return User{}, notFound("user")
	}
	var u User
	err := database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		// Serialize role changes across all users so the "last super_admin"
		// check cannot race.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('mlrunai.users.role'))`); err != nil {
			return err
		}
		var current string
		err := tx.QueryRow(ctx, `SELECT role FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("user")
		}
		if err != nil {
			return err
		}
		if current == "super_admin" && role != "super_admin" {
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 'super_admin'`).Scan(&count); err != nil {
				return err
			}
			if count <= 1 {
				return apperr.LastSuperAdmin()
			}
		}
		u, err = scanUser(tx.QueryRow(ctx, `
			UPDATE users SET role = $2, updated_at = now()
			WHERE id = $1
			RETURNING `+userColumns, userID, role))
		return err
	})
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// Dashboard aggregates the user's workspace overview.
type Dashboard struct {
	ProjectsCount   int    `json:"projects_count"`
	TasksCount      int    `json:"tasks_count"`
	TasksInFlight   int    `json:"tasks_in_flight"`
	SuccessfulTasks int    `json:"successful_tasks"`
	Wallet          Wallet `json:"wallet"`
}

// GetDashboard returns dashboard counts and wallet for the user.
func (s *Service) GetDashboard(ctx context.Context, userID string) (Dashboard, error) {
	var d Dashboard
	if err := s.Pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM projects WHERE user_id = $1),
			(SELECT count(*) FROM tasks WHERE user_id = $1),
			(SELECT count(*) FROM tasks WHERE user_id = $1 AND status = ANY($2::text[])),
			(SELECT count(*) FROM tasks WHERE user_id = $1 AND status = 'succeeded')`,
		userID, InFlightStatuses).Scan(&d.ProjectsCount, &d.TasksCount, &d.TasksInFlight, &d.SuccessfulTasks); err != nil {
		return d, err
	}
	w, err := s.GetWallet(ctx, userID)
	if err != nil {
		return d, err
	}
	d.Wallet = w
	return d, nil
}

// PublicConfig is the public platform configuration payload.
type PublicConfig struct {
	PlatformName        string `json:"platform_name"`
	Announcement        string `json:"announcement"`
	RegistrationEnabled bool   `json:"registration_enabled"`
}

// GetPublicConfig returns the public config subset of settings.
func (s *Service) GetPublicConfig(ctx context.Context) (PublicConfig, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return PublicConfig{}, err
	}
	return PublicConfig{
		PlatformName:        st.PlatformName,
		Announcement:        st.Announcement,
		RegistrationEnabled: st.RegistrationEnabled,
	}, nil
}
