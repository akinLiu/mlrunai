package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"mlrunai/user-api/internal/service"
)

// TestAuthFlow covers scenario 1: register -> dev verification code -> verify ->
// login -> me, plus duplicate email, bad codes, unverified login, resend,
// password reset, registration toggle, CORS and error envelopes.
func TestAuthFlow(t *testing.T) {
	e := newTestEnv(t)

	// --- health & public config ------------------------------------------------
	res, raw := e.doRawResponse(http.MethodGet, "/health", nil, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("health: expected 200, got %d (%s)", res.StatusCode, raw)
	}
	var health map[string]string
	if err := json.Unmarshal(raw, &health); err != nil || health["status"] != "ok" {
		t.Fatalf("health: expected {\"status\":\"ok\"}, got %s", raw)
	}

	var pub service.PublicConfig
	e.do(http.MethodGet, "/api/public/config", "", nil, nil).expect(t, http.StatusOK).decode(t, &pub)
	if pub.PlatformName != "MLRun AI" || !pub.RegistrationEnabled {
		t.Fatalf("unexpected public config: %+v", pub)
	}

	// Unknown route returns the error envelope.
	e.do(http.MethodGet, "/api/does-not-exist", "", nil, nil).expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- register --------------------------------------------------------------
	badEmail := e.do(http.MethodPost, "/api/auth/register", "", map[string]any{
		"email": "not-an-email", "password": defaultPassword, "name": "X",
	}, nil)
	badEmail.expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	weakPw := e.do(http.MethodPost, "/api/auth/register", "", map[string]any{
		"email": "weak@example.com", "password": "short", "name": "X",
	}, nil)
	weakPw.expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	noDigitPw := e.do(http.MethodPost, "/api/auth/register", "", map[string]any{
		"email": "nodigit@example.com", "password": "onlyletters", "name": "X",
	}, nil)
	noDigitPw.expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.doRaw(http.MethodPost, "/api/auth/register", "", "application/json", "{not json").
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")

	reg := e.do(http.MethodPost, "/api/auth/register", "", map[string]any{
		"email": "  Alice@Example.com ", "password": defaultPassword, "name": "Alice",
	}, nil).expect(t, http.StatusCreated)
	var regData registerData
	reg.decode(t, &regData)
	if regData.User.Email != "alice@example.com" {
		t.Fatalf("email not normalized: %q", regData.User.Email)
	}
	if regData.User.Role != "user" || regData.User.Status != "active" {
		t.Fatalf("unexpected role/status: %+v", regData.User)
	}
	if regData.User.EmailVerifiedAt != nil {
		t.Fatalf("new user should not be verified: %+v", regData.User)
	}
	if len(regData.DevVerificationCode) != 6 {
		t.Fatalf("expected 6-digit dev code, got %q", regData.DevVerificationCode)
	}

	// Duplicate email (case-insensitive) is rejected.
	dup := e.do(http.MethodPost, "/api/auth/register", "", map[string]any{
		"email": "ALICE@example.com", "password": defaultPassword, "name": "Alice 2",
	}, nil)
	dup.expectErr(t, http.StatusConflict, "EMAIL_TAKEN")

	// --- unverified login, wrong credentials -----------------------------------
	e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "alice@example.com", "password": defaultPassword,
	}, nil).expectErr(t, http.StatusForbidden, "EMAIL_NOT_VERIFIED")
	e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "alice@example.com", "password": "WrongPassword123",
	}, nil).expectErr(t, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "nobody@example.com", "password": defaultPassword,
	}, nil).expectErr(t, http.StatusUnauthorized, "INVALID_CREDENTIALS")

	// --- verification codes ----------------------------------------------------
	wrongCode := "000000"
	if regData.DevVerificationCode == wrongCode {
		wrongCode = "111111"
	}
	e.do(http.MethodPost, "/api/auth/verify-email", "", map[string]any{
		"email": "alice@example.com", "code": wrongCode,
	}, nil).expectErr(t, http.StatusBadRequest, "INVALID_CODE")
	e.do(http.MethodPost, "/api/auth/verify-email", "", map[string]any{
		"email": "nobody@example.com", "code": "123456",
	}, nil).expectErr(t, http.StatusBadRequest, "INVALID_CODE")

	// Resend immediately after registration hits the 60s cooldown.
	e.do(http.MethodPost, "/api/auth/resend-verification", "", map[string]any{
		"email": "alice@example.com",
	}, nil).expectErr(t, http.StatusTooManyRequests, "TOO_MANY_REQUESTS")

	e.verifyEmail("alice@example.com", regData.DevVerificationCode)
	// Code is single-use.
	e.do(http.MethodPost, "/api/auth/verify-email", "", map[string]any{
		"email": "alice@example.com", "code": regData.DevVerificationCode,
	}, nil).expectErr(t, http.StatusBadRequest, "INVALID_CODE")

	// Resend for verified / unknown accounts is silently ignored.
	var resendOut map[string]any
	e.do(http.MethodPost, "/api/auth/resend-verification", "", map[string]any{
		"email": "alice@example.com",
	}, nil).expect(t, http.StatusOK).decode(t, &resendOut)
	if resendOut["sent"] != true {
		t.Fatalf("expected sent=true, got %v", resendOut)
	}
	if _, has := resendOut["dev_verification_code"]; has {
		t.Fatalf("verified account should not get a new dev code: %v", resendOut)
	}
	e.do(http.MethodPost, "/api/auth/resend-verification", "", map[string]any{
		"email": "ghost@example.com",
	}, nil).expect(t, http.StatusOK).decode(t, &resendOut)
	if resendOut["sent"] != true {
		t.Fatalf("expected sent=true for unknown email, got %v", resendOut)
	}
	if _, has := resendOut["dev_verification_code"]; has {
		t.Fatalf("unknown email should not get a dev code: %v", resendOut)
	}

	// Resend works once the cooldown has elapsed (for an unverified account).
	bobReg := e.register("bob@example.com", defaultPassword, "Bob")
	if _, err := e.Pool.Exec(e.ctx(),
		`UPDATE email_tokens SET created_at = now() - interval '2 minutes' WHERE kind = 'verify_email'`); err != nil {
		t.Fatalf("backdate token: %v", err)
	}
	var renewed struct {
		Sent    bool   `json:"sent"`
		DevCode string `json:"dev_verification_code"`
	}
	e.do(http.MethodPost, "/api/auth/resend-verification", "", map[string]any{
		"email": "bob@example.com",
	}, nil).expect(t, http.StatusOK).decode(t, &renewed)
	if renewed.Sent != true || renewed.DevCode == "" || len(renewed.DevCode) != 6 {
		t.Fatalf("expected new dev verification code, got %+v", renewed)
	}
	if renewed.DevCode == bobReg.DevVerificationCode {
		t.Fatalf("expected a fresh code on resend")
	}
	// The newest code is accepted; the superseded one is not.
	e.do(http.MethodPost, "/api/auth/verify-email", "", map[string]any{
		"email": "bob@example.com", "code": bobReg.DevVerificationCode,
	}, nil).expectErr(t, http.StatusBadRequest, "INVALID_CODE")
	e.verifyEmail("bob@example.com", renewed.DevCode)

	// --- login -> me -----------------------------------------------------------
	token, user := e.login("alice@example.com", defaultPassword)
	if user.Email != "alice@example.com" || user.ID == "" {
		t.Fatalf("unexpected login user: %+v", user)
	}

	// JWT middleware rejections.
	e.do(http.MethodGet, "/api/web/me", "", nil, nil).expectErr(t, http.StatusUnauthorized, "UNAUTHORIZED")
	e.do(http.MethodGet, "/api/web/me", "not-a-jwt", nil, nil).expectErr(t, http.StatusUnauthorized, "UNAUTHORIZED")

	var me struct {
		User   service.User   `json:"user"`
		Wallet service.Wallet `json:"wallet"`
	}
	e.do(http.MethodGet, "/api/web/me", token, nil, nil).expect(t, http.StatusOK).decode(t, &me)
	if me.User.ID != user.ID || me.User.Email != "alice@example.com" {
		t.Fatalf("unexpected me user: %+v", me.User)
	}
	if me.Wallet.AvailableMicros != 0 || me.Wallet.FrozenMicros != 0 || me.Wallet.Currency != "USD" {
		t.Fatalf("unexpected initial wallet: %+v", me.Wallet)
	}

	var patched struct {
		User service.User `json:"user"`
	}
	e.do(http.MethodPatch, "/api/web/me", token, map[string]any{"name": "Alice Updated"}, nil).
		expect(t, http.StatusOK).decode(t, &patched)
	if patched.User.Name != "Alice Updated" {
		t.Fatalf("profile not updated: %+v", patched.User)
	}
	e.do(http.MethodPatch, "/api/web/me", token, map[string]any{"name": "   "}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")

	var dash service.Dashboard
	e.do(http.MethodGet, "/api/web/dashboard", token, nil, nil).expect(t, http.StatusOK).decode(t, &dash)
	if dash.ProjectsCount != 1 || dash.TasksCount != 0 || dash.Wallet.Currency != "USD" {
		t.Fatalf("unexpected dashboard: %+v", dash)
	}

	// --- forgot / reset password ----------------------------------------------
	var forgot map[string]any
	e.do(http.MethodPost, "/api/auth/forgot-password", "", map[string]any{
		"email": "ghost@example.com",
	}, nil).expect(t, http.StatusOK).decode(t, &forgot)
	if forgot["sent"] != true {
		t.Fatalf("expected sent=true, got %v", forgot)
	}
	if _, has := forgot["dev_code"]; has {
		t.Fatalf("unknown email must not return a reset code: %v", forgot)
	}
	var forgotAlice struct {
		Sent    bool   `json:"sent"`
		DevCode string `json:"dev_code"`
	}
	e.do(http.MethodPost, "/api/auth/forgot-password", "", map[string]any{
		"email": "alice@example.com",
	}, nil).expect(t, http.StatusOK).decode(t, &forgotAlice)
	if forgotAlice.DevCode == "" {
		t.Fatalf("expected dev_code in development mode")
	}
	badReset := "000000"
	if forgotAlice.DevCode == badReset {
		badReset = "111111"
	}
	e.do(http.MethodPost, "/api/auth/reset-password", "", map[string]any{
		"email": "alice@example.com", "code": badReset, "new_password": "NewPassword456",
	}, nil).expectErr(t, http.StatusBadRequest, "INVALID_CODE")
	e.do(http.MethodPost, "/api/auth/reset-password", "", map[string]any{
		"email": "alice@example.com", "code": forgotAlice.DevCode, "new_password": "weak",
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	var resetOut struct {
		Reset bool `json:"reset"`
	}
	e.do(http.MethodPost, "/api/auth/reset-password", "", map[string]any{
		"email": "alice@example.com", "code": forgotAlice.DevCode, "new_password": "NewPassword456",
	}, nil).expect(t, http.StatusOK).decode(t, &resetOut)
	if !resetOut.Reset {
		t.Fatalf("reset flag should be true")
	}
	e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "alice@example.com", "password": defaultPassword,
	}, nil).expectErr(t, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	newToken, _ := e.login("alice@example.com", "NewPassword456")

	// --- disabled account ------------------------------------------------------
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE users SET status = 'disabled' WHERE id = $1`, user.ID); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	e.do(http.MethodGet, "/api/web/me", newToken, nil, nil).expectErr(t, http.StatusForbidden, "ACCOUNT_DISABLED")
	e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "alice@example.com", "password": "NewPassword456",
	}, nil).expectErr(t, http.StatusForbidden, "ACCOUNT_DISABLED")
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE users SET status = 'active' WHERE id = $1`, user.ID); err != nil {
		t.Fatalf("re-enable user: %v", err)
	}

	// --- registration toggle ---------------------------------------------------
	e.setSetting("registration_enabled", "false")
	e.do(http.MethodPost, "/api/auth/register", "", map[string]any{
		"email": "carol@example.com", "password": defaultPassword, "name": "Carol",
	}, nil).expectErr(t, http.StatusForbidden, "REGISTRATION_DISABLED")
	e.do(http.MethodGet, "/api/public/config", "", nil, nil).expect(t, http.StatusOK).decode(t, &pub)
	if pub.RegistrationEnabled {
		t.Fatalf("public config should report registration disabled")
	}
	e.setSetting("registration_enabled", "true")

	// --- CORS ------------------------------------------------------------------
	origin := e.Cfg.FrontendBaseURL
	res, raw = e.doRawResponse(http.MethodOptions, "/api/web/me", map[string]string{
		"Origin":                        origin,
		"Access-Control-Request-Method": "GET",
	}, nil)
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight: expected 204, got %d (%s)", res.StatusCode, raw)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != origin {
		t.Fatalf("expected ACAO %q, got %q", origin, got)
	}
	if got := res.Header.Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") || !strings.Contains(got, "Idempotency-Key") {
		t.Fatalf("unexpected allow-headers: %q", got)
	}
	res, _ = e.doRawResponse(http.MethodGet, "/health", map[string]string{
		"Origin": "http://evil.example.com",
	}, nil)
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("disallowed origin must not get ACAO, got %q", got)
	}
	res, _ = e.doRawResponse(http.MethodGet, "/api/public/config", map[string]string{
		"Origin": origin,
	}, nil)
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != origin {
		t.Fatalf("expected ACAO on simple request, got %q", got)
	}

	// The old token (from before logout-free password reset) is still valid for
	// its lifetime; a fresh login works as well.
	e.do(http.MethodGet, "/api/web/me", token, nil, nil).expect(t, http.StatusOK)
}
