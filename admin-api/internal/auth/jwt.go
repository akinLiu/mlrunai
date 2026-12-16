// Package auth issues and verifies admin JWTs (HS256, aud="admin", 12h TTL).
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// AudienceAdmin is the audience claim required on admin tokens.
	AudienceAdmin = "admin"
	// TokenTTL is the admin token lifetime (12 hours).
	TokenTTL = 12 * time.Hour
	// RoleAdmin and RoleSuperAdmin are the roles allowed to use admin-api.
	RoleAdmin      = "admin"
	RoleSuperAdmin = "super_admin"
	// RoleUser is the regular (non-admin) role.
	RoleUser = "user"
)

// ErrInvalidToken is returned for any malformed, expired or otherwise invalid token.
var ErrInvalidToken = errors.New("invalid token")

// AdminClaims are the JWT claims carried by admin tokens.
type AdminClaims struct {
	jwt.RegisteredClaims
	Email string `json:"email"`
	Role  string `json:"role"`
}

// IsAdminRole reports whether role may access admin-api.
func IsAdminRole(role string) bool {
	return role == RoleAdmin || role == RoleSuperAdmin
}

// IssueAdminToken signs an HS256 admin token with the given ttl.
func IssueAdminToken(secret, userID, email, role string, now time.Time, ttl time.Duration) (string, error) {
	if secret == "" {
		return "", errors.New("admin jwt secret is empty")
	}
	if !IsAdminRole(role) {
		return "", fmt.Errorf("role %q cannot be issued an admin token", role)
	}
	claims := AdminClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			Audience:  jwt.ClaimStrings{AudienceAdmin},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
		Email: email,
		Role:  role,
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// ParseAdminToken verifies signature, algorithm, audience, expiry and admin role
// claims. The current time is provided by the caller for testability.
func ParseAdminToken(secret, tokenString string, now time.Time) (*AdminClaims, error) {
	if secret == "" || tokenString == "" {
		return nil, ErrInvalidToken
	}
	claims := &AdminClaims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithAudience(AudienceAdmin),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(func() time.Time { return now }),
	)
	token, err := parser.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return []byte(secret), nil
	})
	if err != nil || token == nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	if claims.Subject == "" || claims.Email == "" || !IsAdminRole(claims.Role) {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
