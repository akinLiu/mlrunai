package auth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-admin-jwt-secret"

func decodeSegment(t *testing.T, token string, index int) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token does not have 3 segments: %q", token)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[index])
	if err != nil {
		t.Fatalf("decode segment %d: %v", index, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal segment %d: %v", index, err)
	}
	return out
}

func TestIssueAndParseAdminToken(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	token, err := IssueAdminToken(testSecret, "user-123", "admin@example.com", RoleSuperAdmin, now, TokenTTL)
	if err != nil {
		t.Fatalf("IssueAdminToken: %v", err)
	}

	header := decodeSegment(t, token, 0)
	if header["alg"] != "HS256" {
		t.Errorf("alg = %v, want HS256", header["alg"])
	}
	claimsRaw := decodeSegment(t, token, 1)
	switch aud := claimsRaw["aud"].(type) {
	case string:
		if aud != AudienceAdmin {
			t.Errorf("aud = %q, want %q", aud, AudienceAdmin)
		}
	case []any:
		if len(aud) != 1 || aud[0] != AudienceAdmin {
			t.Errorf("aud = %v, want [%q]", aud, AudienceAdmin)
		}
	default:
		t.Errorf("unexpected aud claim: %v", claimsRaw["aud"])
	}
	if claimsRaw["sub"] != "user-123" {
		t.Errorf("sub = %v", claimsRaw["sub"])
	}
	if claimsRaw["email"] != "admin@example.com" {
		t.Errorf("email = %v", claimsRaw["email"])
	}
	if claimsRaw["role"] != RoleSuperAdmin {
		t.Errorf("role = %v", claimsRaw["role"])
	}
	exp, ok := claimsRaw["exp"].(float64)
	if !ok {
		t.Fatalf("exp claim missing or not numeric: %v", claimsRaw["exp"])
	}
	if got := time.Unix(int64(exp), 0).UTC(); !got.Equal(now.Add(12 * time.Hour)) {
		t.Errorf("exp = %s, want %s", got, now.Add(12*time.Hour))
	}

	claims, err := ParseAdminToken(testSecret, token, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("ParseAdminToken: %v", err)
	}
	if claims.Subject != "user-123" || claims.Email != "admin@example.com" || claims.Role != RoleSuperAdmin {
		t.Errorf("unexpected claims: %+v", claims)
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != AudienceAdmin {
		t.Errorf("audience = %v", claims.Audience)
	}
}

func TestParseTokenRejectsExpired(t *testing.T) {
	issued := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	token, err := IssueAdminToken(testSecret, "u1", "a@example.com", RoleAdmin, issued, TokenTTL)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := ParseAdminToken(testSecret, token, issued.Add(12*time.Hour+time.Second)); err == nil {
		t.Fatal("expected expired token to be rejected")
	}
	// Valid right before expiry.
	if _, err := ParseAdminToken(testSecret, token, issued.Add(11*time.Hour)); err != nil {
		t.Fatalf("token should be valid before expiry: %v", err)
	}
}

func TestParseTokenRejectsWrongSecret(t *testing.T) {
	now := time.Now()
	token, _ := IssueAdminToken(testSecret, "u1", "a@example.com", RoleAdmin, now, TokenTTL)
	if _, err := ParseAdminToken("other-secret", token, now); err == nil {
		t.Fatal("expected token signed with a different secret to be rejected")
	}
}

func TestParseTokenRejectsUserAudience(t *testing.T) {
	now := time.Now()
	// Simulates a user-api token: aud=user, possibly signed with the same secret.
	claims := AdminClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "u1",
			Audience:  jwt.ClaimStrings{"user"},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(7 * 24 * time.Hour)),
		},
		Email: "u@example.com",
		Role:  RoleAdmin,
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := ParseAdminToken(testSecret, token, now); err == nil {
		t.Fatal("expected token with aud=user to be rejected")
	}
}

func TestParseTokenRejectsNonAdminRole(t *testing.T) {
	now := time.Now()
	claims := AdminClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "u1",
			Audience:  jwt.ClaimStrings{AudienceAdmin},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
		Email: "u@example.com",
		Role:  RoleUser,
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := ParseAdminToken(testSecret, token, now); err == nil {
		t.Fatal("expected token with role=user to be rejected")
	}
}

func TestParseTokenRejectsMissingClaims(t *testing.T) {
	now := time.Now()
	// Missing exp.
	noExp := AdminClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:  "u1",
			Audience: jwt.ClaimStrings{AudienceAdmin},
		},
		Email: "a@example.com",
		Role:  RoleAdmin,
	}
	tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, noExp).SignedString([]byte(testSecret))
	if _, err := ParseAdminToken(testSecret, tok, now); err == nil {
		t.Fatal("expected token without exp to be rejected")
	}

	// Missing subject.
	noSub := AdminClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{AudienceAdmin},
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
		Email: "a@example.com",
		Role:  RoleAdmin,
	}
	tok, _ = jwt.NewWithClaims(jwt.SigningMethodHS256, noSub).SignedString([]byte(testSecret))
	if _, err := ParseAdminToken(testSecret, tok, now); err == nil {
		t.Fatal("expected token without sub to be rejected")
	}
}

func TestParseTokenRejectsOtherAlgorithms(t *testing.T) {
	now := time.Now()
	claims := AdminClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "u1",
			Audience:  jwt.ClaimStrings{AudienceAdmin},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
		Email: "a@example.com",
		Role:  RoleAdmin,
	}
	hs512, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("sign hs512: %v", err)
	}
	if _, err := ParseAdminToken(testSecret, hs512, now); err == nil {
		t.Fatal("expected HS512 token to be rejected")
	}
	if _, err := ParseAdminToken(testSecret, "not.a.jwt", now); err == nil {
		t.Fatal("expected malformed token to be rejected")
	}
	if _, err := ParseAdminToken("", hs512, now); err == nil {
		t.Fatal("expected empty secret to be rejected")
	}
}

func TestIssueTokenRejectsNonAdminRole(t *testing.T) {
	if _, err := IssueAdminToken(testSecret, "u1", "u@example.com", RoleUser, time.Now(), TokenTTL); err == nil {
		t.Fatal("expected issuing a token for role=user to fail")
	}
	if _, err := IssueAdminToken("", "u1", "u@example.com", RoleAdmin, time.Now(), TokenTTL); err == nil {
		t.Fatal("expected issuing a token with empty secret to fail")
	}
}
