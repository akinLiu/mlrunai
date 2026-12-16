package secure

import (
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestEncryptDecryptRoundtrip(t *testing.T) {
	enc, err := Encrypt("test-config-encryption-key", "sk-upstream-secret-123")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if enc == "" || strings.Contains(enc, "sk-upstream-secret-123") {
		t.Fatalf("ciphertext looks wrong: %q", enc)
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		t.Fatalf("ciphertext is not std base64: %v", err)
	}
	if len(raw) < 12+16 {
		t.Fatalf("ciphertext too short: %d bytes", len(raw))
	}

	got, err := Decrypt("test-config-encryption-key", enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != "sk-upstream-secret-123" {
		t.Fatalf("decrypted = %q", got)
	}

	// Different plaintexts produce different ciphertexts (random nonce).
	enc2, err := Encrypt("test-config-encryption-key", "sk-upstream-secret-123")
	if err != nil {
		t.Fatalf("Encrypt 2: %v", err)
	}
	if enc2 == enc {
		t.Fatal("two encryptions of the same plaintext must differ (random nonce)")
	}
}

func TestDecryptFailures(t *testing.T) {
	enc, err := Encrypt("key-one", "secret-value")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := Decrypt("key-two", enc); err == nil {
		t.Fatal("expected error with wrong key")
	}
	if _, err := Decrypt("key-one", "not-base64!!!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	if _, err := Decrypt("key-one", base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("expected error for short ciphertext")
	}
	// Flip a bit in the sealed payload.
	raw, _ := base64.StdEncoding.DecodeString(enc)
	raw[len(raw)-1] ^= 0x01
	if _, err := Decrypt("key-one", base64.StdEncoding.EncodeToString(raw)); err == nil {
		t.Fatal("expected error for tampered ciphertext")
	}
	// Empty secrets derive a deterministic key and round-trip like any other.
	encEmpty, err := Encrypt("", "x")
	if err != nil {
		t.Fatalf("Encrypt empty key: %v", err)
	}
	if got, err := Decrypt("", encEmpty); err != nil || got != "x" {
		t.Fatalf("Decrypt empty key = %q, %v", got, err)
	}
}

func TestDeriveKeyAndHashes(t *testing.T) {
	k1 := DeriveKey("abc")
	if len(k1) != 32 {
		t.Fatalf("derived key length = %d", len(k1))
	}
	if string(k1) != string(DeriveKey("abc")) {
		t.Fatal("DeriveKey must be deterministic")
	}
	if string(k1) == string(DeriveKey("abd")) {
		t.Fatal("different secrets must derive different keys")
	}
	sum := SHA256Hex("hello")
	if len(sum) != 64 {
		t.Fatalf("sha256 hex length = %d", len(sum))
	}
	if _, err := hex.DecodeString(sum); err != nil {
		t.Fatalf("sha256 hex invalid: %v", err)
	}
	h, err := RandomHex(16)
	if err != nil || len(h) != 32 {
		t.Fatalf("RandomHex(16) = %q, %v", h, err)
	}
	h2, _ := RandomHex(16)
	if h == h2 {
		t.Fatal("RandomHex must produce random values")
	}
}

func TestPasswordHashingAndValidation(t *testing.T) {
	hash, err := HashPassword("Passw0rd!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$2a$10$") && !strings.HasPrefix(hash, "$2b$10$") {
		t.Fatalf("bcrypt cost prefix unexpected: %q", hash[:7])
	}
	if !CheckPassword(hash, "Passw0rd!") {
		t.Fatal("CheckPassword should accept correct password")
	}
	if CheckPassword(hash, "Passw0rd?") {
		t.Fatal("CheckPassword should reject wrong password")
	}
	if !CheckPassword(hash, "Passw0rd!") {
		t.Fatal("CheckPassword should remain deterministic")
	}
	// Short password still hashes/checks (validation is separate).
	shortHash, err := HashPassword("short")
	if err != nil {
		t.Fatalf("HashPassword short: %v", err)
	}
	if !CheckPassword(shortHash, "short") {
		t.Fatal("short password should verify")
	}
}

func TestValidatePassword(t *testing.T) {
	valid := []string{"Passw0rd", "abcdefg1", "12345678a", "A1b2c3d4e5"}
	for _, p := range valid {
		if err := ValidatePassword(p); err != nil {
			t.Errorf("ValidatePassword(%q) = %v, want nil", p, err)
		}
	}
	invalid := []string{"", "short1", "abcdefgh", "12345678", "a1b2c3d", "        ", strings.Repeat("a1", 40)}
	for _, p := range invalid {
		if err := ValidatePassword(p); err == nil {
			t.Errorf("ValidatePassword(%q) = nil, want error", p)
		}
	}
}

func TestJWTGenerateParse(t *testing.T) {
	m := NewJWTManager("jwt-secret-for-tests", 0) // default 7 days
	token, err := m.Generate("11111111-1111-1111-1111-111111111111", "user@example.com", "user")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	claims, err := m.Parse(token)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if claims.Subject != "11111111-1111-1111-1111-111111111111" || claims.Email != "user@example.com" || claims.Role != "user" {
		t.Fatalf("claims = %+v", claims)
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != "user" {
		t.Fatalf("audience = %v", claims.Audience)
	}
	ttl := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time)
	if ttl != 7*24*time.Hour {
		t.Fatalf("ttl = %s, want 7d", ttl)
	}

	// Wrong secret.
	other := NewJWTManager("another-secret", 0)
	if _, err := other.Parse(token); err == nil {
		t.Fatal("expected error with wrong secret")
	}
	// Wrong audience.
	wrongAud, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		Email: "a@b.c",
		Role:  "user",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "u",
			Audience:  jwt.ClaimStrings{"admin"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}).SignedString([]byte("jwt-secret-for-tests"))
	if _, err := m.Parse(wrongAud); err == nil {
		t.Fatal("expected error for wrong audience")
	}
	// Expired token.
	expired, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		Email: "a@b.c",
		Role:  "user",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "u",
			Audience:  jwt.ClaimStrings{"user"},
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		},
	}).SignedString([]byte("jwt-secret-for-tests"))
	if _, err := m.Parse(expired); err == nil {
		t.Fatal("expected error for expired token")
	}
	// alg=none must be rejected.
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "u",
			Audience:  jwt.ClaimStrings{"user"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := m.Parse(none); err == nil {
		t.Fatal("expected error for alg=none token")
	}
}

func TestAssetSigning(t *testing.T) {
	const secret = "asset-signing-secret"
	const assetID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	const userID = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	exp := time.Now().Add(24 * time.Hour).Unix()

	sig := SignAssetPayload(secret, assetID, userID, exp)
	if len(sig) != 64 {
		t.Fatalf("sig length = %d", len(sig))
	}
	if _, err := hex.DecodeString(sig); err != nil {
		t.Fatalf("sig is not hex: %v", err)
	}
	if !VerifyAssetSignature(secret, assetID, userID, sig, exp) {
		t.Fatal("signature should verify")
	}
	if VerifyAssetSignature("wrong-secret", assetID, userID, sig, exp) {
		t.Fatal("wrong secret must not verify")
	}
	if VerifyAssetSignature(secret, assetID, userID, sig, exp+1) {
		t.Fatal("tampered expiry must not verify")
	}
	if VerifyAssetSignature(secret, "other-asset", userID, sig, exp) {
		t.Fatal("different asset id must not verify")
	}
	if VerifyAssetSignature(secret, assetID, "other-user", sig, exp) {
		t.Fatal("different user id must not verify")
	}
	if VerifyAssetSignature(secret, assetID, userID, "zz", exp) {
		t.Fatal("malformed signature must not verify")
	}

	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	u := SignedAssetURL("http://localhost:8080/", secret, assetID, userID, now)
	prefix := "http://localhost:8080/api/files/" + assetID + "?exp="
	if !strings.HasPrefix(u, prefix) {
		t.Fatalf("signed URL = %q", u)
	}
	rest := strings.TrimPrefix(u, prefix)
	parts := strings.Split(rest, "&sig=")
	if len(parts) != 2 {
		t.Fatalf("signed URL missing sig: %q", u)
	}
	wantExp := now.Add(AssetURLTTL).Unix()
	if parts[0] != strconv.FormatInt(wantExp, 10) {
		t.Fatalf("exp = %s, want %d", parts[0], wantExp)
	}
	if !VerifyAssetSignature(secret, assetID, userID, parts[1], wantExp) {
		t.Fatal("URL signature should verify")
	}
}

func TestGenerateCodesAndAPIKeySecret(t *testing.T) {
	re := regexp.MustCompile(`^[0-9]{6}$`)
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		code, err := GenerateVerificationCode()
		if err != nil {
			t.Fatalf("GenerateVerificationCode: %v", err)
		}
		if !re.MatchString(code) {
			t.Fatalf("code %q is not 6 digits", code)
		}
		seen[code] = true
	}
	if len(seen) < 2 {
		t.Fatal("verification codes should not all be identical")
	}
	if c, err := GenerateNumericCode(4); err != nil || len(c) != 4 {
		t.Fatalf("GenerateNumericCode(4) = %q, %v", c, err)
	}
	if _, err := GenerateNumericCode(0); err == nil {
		t.Fatal("expected error for n=0")
	}

	secret, err := GenerateAPIKeySecret()
	if err != nil {
		t.Fatalf("GenerateAPIKeySecret: %v", err)
	}
	if !strings.HasPrefix(secret, "sk_live_") {
		t.Fatalf("secret prefix = %q", secret)
	}
	if len(secret) != len("sk_live_")+48 {
		t.Fatalf("secret length = %d", len(secret))
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(secret, "sk_live_")); err != nil {
		t.Fatalf("secret suffix is not hex: %v", err)
	}
	secret2, _ := GenerateAPIKeySecret()
	if secret == secret2 {
		t.Fatal("two secrets must differ")
	}
}
