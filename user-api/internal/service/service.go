// Package service contains the business logic of user-api: authentication,
// wallet/ledger operations, catalog, projects, assets, API keys and tasks.
package service

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mlrunai/user-api/internal/config"
	"mlrunai/user-api/internal/mailer"
	"mlrunai/user-api/internal/secure"
	"mlrunai/user-api/internal/storage"
)

// Service is the central business-logic object shared by HTTP handlers and the
// background worker.
type Service struct {
	Pool    *pgxpool.Pool
	Cfg     *config.Config
	Storage storage.Storage
	Mail    mailer.Mailer
	JWT     *secure.JWTManager
	Now     func() time.Time
	Logger  *log.Logger
}

// New constructs a Service.
func New(pool *pgxpool.Pool, cfg *config.Config, st storage.Storage, mail mailer.Mailer, logger *log.Logger) *Service {
	if logger == nil {
		logger = log.Default()
	}
	return &Service{
		Pool:    pool,
		Cfg:     cfg,
		Storage: st,
		Mail:    mail,
		JWT:     secure.NewJWTManager(cfg.UserJWTSecret, 7*24*time.Hour),
		Now:     time.Now,
		Logger:  logger,
	}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

// User is the public JSON representation of a user account.
type User struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	Name            string     `json:"name"`
	Role            string     `json:"role"`
	Status          string     `json:"status"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

// Wallet is the public JSON representation of a user's wallet.
type Wallet struct {
	AvailableMicros int64  `json:"available_micros"`
	FrozenMicros    int64  `json:"frozen_micros"`
	Currency        string `json:"currency"`
}

// LedgerEntry is the public JSON representation of an immutable ledger entry.
type LedgerEntry struct {
	ID                    string    `json:"id"`
	Type                  string    `json:"type"`
	AvailableDeltaMicros  int64     `json:"available_delta_micros"`
	FrozenDeltaMicros     int64     `json:"frozen_delta_micros"`
	BalanceAfterAvailable int64     `json:"balance_after_available"`
	BalanceAfterFrozen    int64     `json:"balance_after_frozen"`
	ReferenceType         string    `json:"reference_type"`
	ReferenceID           string    `json:"reference_id"`
	Note                  string    `json:"note"`
	CreatedAt             time.Time `json:"created_at"`
}

// Page is a validated pagination request.
type Page struct {
	Page     int
	PageSize int
}

// Offset returns the SQL offset.
func (p Page) Offset() int { return (p.Page - 1) * p.PageSize }

// Paginated is the generic paginated response envelope payload.
type Paginated[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

func utc(t time.Time) time.Time { return t.UTC() }

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

const userColumns = `id::text, email, name, role, status, email_verified_at, created_at`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.Status, &u.EmailVerifiedAt, &u.CreatedAt)
	if err != nil {
		return User{}, err
	}
	u.EmailVerifiedAt = utcPtr(u.EmailVerifiedAt)
	u.CreatedAt = utc(u.CreatedAt)
	return u, nil
}

// GetUser loads a user by id.
func (s *Service) GetUser(ctx context.Context, userID string) (User, error) {
	if _, err := uuid.Parse(userID); err != nil {
		return User{}, notFound("user")
	}
	u, err := scanUser(s.Pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, notFound("user")
	}
	return u, err
}
