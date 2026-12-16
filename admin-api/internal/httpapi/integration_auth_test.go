package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"mlrunai/admin-api/internal/auth"
)

const missingUUID = "00000000-0000-4000-8000-000000000000"

func TestIntegrationHealthAndRouting(t *testing.T) {
	e := newTestEnv(t)

	// GET /health is public.
	var health struct {
		Status string `json:"status"`
	}
	e.doOK("GET", "/health", "", nil, http.StatusOK, &health)
	if health.Status != "ok" {
		t.Fatalf("health status = %q, want ok", health.Status)
	}

	// Unknown routes and methods return JSON error envelopes.
	e.expectError("GET", "/api/admin/does-not-exist", "", nil, http.StatusNotFound, "NOT_FOUND")
	e.expectError("DELETE", "/api/admin/me", "", nil, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")

	// Protected endpoints require a bearer token.
	e.expectError("GET", "/api/admin/me", "", nil, http.StatusUnauthorized, "UNAUTHORIZED")
	e.expectError("GET", "/api/admin/users", "", nil, http.StatusUnauthorized, "UNAUTHORIZED")
	e.expectError("GET", "/api/admin/dashboard", "not-a-token", nil, http.StatusUnauthorized, "INVALID_TOKEN")
}

func TestIntegrationAuthLogin(t *testing.T) {
	e := newTestEnv(t)

	adminID := e.createUser("Admin@Example.com", "Ada Admin", "admin", "active", true)
	superID := e.createUser("super@example.com", "Sam Super", "super_admin", "active", true)
	e.createUser("user@example.com", "Uma User", "user", "active", true)
	e.createUser("disabled-admin@example.com", "Dan Disabled", "admin", "disabled", true)

	// Wrong password, unknown email, missing fields.
	e.expectError("POST", "/api/admin/auth/login", "", map[string]string{"email": "admin@example.com", "password": "wrong"}, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	e.expectError("POST", "/api/admin/auth/login", "", map[string]string{"email": "nobody@example.com", "password": textPassword}, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	e.expectError("POST", "/api/admin/auth/login", "", map[string]string{"email": "admin@example.com"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("POST", "/api/admin/auth/login", "", map[string]string{"password": textPassword}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("POST", "/api/admin/auth/login", "", "not-json", http.StatusBadRequest, "VALIDATION_ERROR")

	// Non-admin and disabled accounts are rejected with specific codes.
	e.expectError("POST", "/api/admin/auth/login", "", map[string]string{"email": "user@example.com", "password": textPassword}, http.StatusForbidden, "NOT_ADMIN")
	e.expectError("POST", "/api/admin/auth/login", "", map[string]string{"email": "disabled-admin@example.com", "password": textPassword}, http.StatusForbidden, "ACCOUNT_DISABLED")

	// Email lookup is case-insensitive; the canonical stored email is returned.
	var out struct {
		Token string  `json:"token"`
		User  UserDTO `json:"user"`
	}
	e.doOK("POST", "/api/admin/auth/login", "", map[string]string{"email": "ADMIN@example.com", "password": textPassword}, http.StatusOK, &out)
	if out.User.ID != adminID || out.User.Role != "admin" || out.User.Status != "active" {
		t.Fatalf("login user = %+v", out.User)
	}
	if out.User.Email != "Admin@Example.com" {
		t.Fatalf("login email = %q, want stored casing", out.User.Email)
	}
	if out.User.EmailVerifiedAt == nil {
		t.Fatalf("expected email_verified_at to be set")
	}

	// Token is HS256, aud=admin, 12h TTL, carrying sub/email/role.
	claims, err := auth.ParseAdminToken(e.cfg.AdminJWTSecret, out.Token, time.Now())
	if err != nil {
		t.Fatalf("issued token did not parse: %v", err)
	}
	if claims.Subject != adminID || claims.Email != "Admin@Example.com" || claims.Role != "admin" {
		t.Fatalf("claims = %+v", claims)
	}
	if claims.ExpiresAt == nil || claims.IssuedAt == nil {
		t.Fatalf("missing iat/exp claims: %+v", claims.RegisteredClaims)
	}
	if ttl := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time); ttl != 12*time.Hour {
		t.Fatalf("token ttl = %v, want 12h", ttl)
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != "admin" {
		t.Fatalf("audience = %v, want [admin]", claims.Audience)
	}
	header := decodeJWTPart(t, out.Token, 0)
	if header["alg"] != "HS256" {
		t.Fatalf("jwt alg = %v, want HS256", header["alg"])
	}

	// /me returns the fresh DB user for the token.
	var me UserDTO
	e.doOK("GET", "/api/admin/me", out.Token, nil, http.StatusOK, &me)
	if me.ID != adminID || me.Email != "Admin@Example.com" || me.Role != "admin" {
		t.Fatalf("me = %+v", me)
	}

	// super_admin login also works.
	superToken, superUser := e.login("super@example.com", textPassword)
	if superUser.ID != superID || superUser.Role != "super_admin" {
		t.Fatalf("super login user = %+v", superUser)
	}
	var superMe UserDTO
	e.doOK("GET", "/api/admin/me", superToken, nil, http.StatusOK, &superMe)
	if superMe.Role != "super_admin" {
		t.Fatalf("super me role = %q", superMe.Role)
	}
}

// decodeJWTPart decodes the header (0) or payload (1) of a JWT without verifying.
func decodeJWTPart(t *testing.T, token string, part int) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token does not have 3 parts")
	}
	raw, err := jwt.NewParser().DecodeSegment(parts[part])
	if err != nil {
		t.Fatalf("decode jwt part %d: %v", part, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal jwt part %d: %v", part, err)
	}
	return m
}

func TestIntegrationAuthTokenRejection(t *testing.T) {
	e := newTestEnv(t)
	adminID, adminToken := e.adminUser()
	_ = adminID

	// Token signed with the admin secret but audience "user" (a user-api token).
	userAudToken := signTestToken(t, e.cfg.AdminJWTSecret, jwt.MapClaims{
		"sub":   adminID,
		"aud":   "user",
		"email": "admin@test.local",
		"role":  "admin",
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	e.expectError("GET", "/api/admin/me", userAudToken, nil, http.StatusUnauthorized, "INVALID_TOKEN")

	// Token signed with a different (user-api) secret and audience "user".
	userSecretToken := signTestToken(t, "user-api-jwt-secret", jwt.MapClaims{
		"sub":   adminID,
		"aud":   "user",
		"email": "admin@test.local",
		"role":  "admin",
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	e.expectError("GET", "/api/admin/me", userSecretToken, nil, http.StatusUnauthorized, "INVALID_TOKEN")

	// Admin audience but signed with the wrong secret.
	wrongSecretToken := signTestToken(t, "wrong-secret", jwt.MapClaims{
		"sub":   adminID,
		"aud":   "admin",
		"email": "admin@test.local",
		"role":  "admin",
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	e.expectError("GET", "/api/admin/me", wrongSecretToken, nil, http.StatusUnauthorized, "INVALID_TOKEN")

	// Expired token.
	expired, err := auth.IssueAdminToken(e.cfg.AdminJWTSecret, adminID, "admin@test.local", "admin", time.Now().Add(-13*time.Hour), auth.TokenTTL)
	if err != nil {
		t.Fatalf("issue expired token: %v", err)
	}
	e.expectError("GET", "/api/admin/me", expired, nil, http.StatusUnauthorized, "INVALID_TOKEN")

	// Token for a nonexistent user.
	ghost, err := auth.IssueAdminToken(e.cfg.AdminJWTSecret, missingUUID, "ghost@example.com", "admin", time.Now(), time.Hour)
	if err != nil {
		t.Fatalf("issue ghost token: %v", err)
	}
	e.expectError("GET", "/api/admin/me", ghost, nil, http.StatusUnauthorized, "INVALID_TOKEN")

	// Token claiming admin role for a user whose DB role is "user".
	regularID := e.createUser("regular@example.com", "Reg User", "user", "active", true)
	forgedRole, err := auth.IssueAdminToken(e.cfg.AdminJWTSecret, regularID, "regular@example.com", "admin", time.Now(), time.Hour)
	if err != nil {
		t.Fatalf("issue forged role token: %v", err)
	}
	e.expectError("GET", "/api/admin/me", forgedRole, nil, http.StatusUnauthorized, "INVALID_TOKEN")

	// Malformed Authorization headers.
	for _, header := range []string{"Bearer", "Basic abc", "Bearer a.b.c", "Token xyz"} {
		status, raw, _ := doHTTP(t, e.server.URL, "GET", "/api/admin/me", "", nil, map[string]string{"Authorization": header})
		if status != http.StatusUnauthorized {
			t.Fatalf("auth header %q: status = %d, want 401 (body=%s)", header, status, raw)
		}
	}

	// Disabling the account invalidates an already-issued token.
	// (The token is valid before the status change.)
	e.doOK("GET", "/api/admin/me", adminToken, nil, http.StatusOK, nil)
	if _, err := e.pool.Exec(e.ctx(), `UPDATE users SET status = 'disabled' WHERE id = $1`, adminID); err != nil {
		t.Fatalf("disable admin: %v", err)
	}
	e.expectError("GET", "/api/admin/me", adminToken, nil, http.StatusUnauthorized, "ACCOUNT_DISABLED")

	// Re-enabling but demoting the role invalidates access as well.
	if _, err := e.pool.Exec(e.ctx(), `UPDATE users SET status = 'active', role = 'user' WHERE id = $1`, adminID); err != nil {
		t.Fatalf("demote admin: %v", err)
	}
	e.expectError("GET", "/api/admin/me", adminToken, nil, http.StatusUnauthorized, "INVALID_TOKEN")
}

func signTestToken(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign test token: %v", err)
	}
	return signed
}

func TestIntegrationCORS(t *testing.T) {
	e := newTestEnv(t)

	// Preflight from the configured frontend origin is answered with 204.
	status, raw, headers := doHTTP(t, e.server.URL, "OPTIONS", "/api/admin/auth/login", "", nil, map[string]string{
		"Origin":                         "http://localhost:5174",
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "authorization,content-type",
	})
	if status != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204 (body=%s)", status, raw)
	}
	if got := headers.Get("Access-Control-Allow-Origin"); got != "http://localhost:5174" {
		t.Fatalf("preflight ACAO = %q", got)
	}
	if got := headers.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "PATCH") || !strings.Contains(got, "DELETE") {
		t.Fatalf("preflight methods = %q", got)
	}
	if got := headers.Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") {
		t.Fatalf("preflight headers = %q", got)
	}

	// Actual requests from the allowed origin receive CORS headers.
	status, _, headers = doHTTP(t, e.server.URL, "GET", "/health", "", nil, map[string]string{"Origin": "http://localhost:5174"})
	if status != http.StatusOK {
		t.Fatalf("health with origin status = %d", status)
	}
	if got := headers.Get("Access-Control-Allow-Origin"); got != "http://localhost:5174" {
		t.Fatalf("GET ACAO = %q", got)
	}

	// Other origins do not receive CORS headers.
	_, _, headers = doHTTP(t, e.server.URL, "GET", "/health", "", nil, map[string]string{"Origin": "http://evil.example"})
	if got := headers.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("unexpected ACAO for foreign origin: %q", got)
	}
}
