package integration

import (
	"net/http"
	"testing"

	"mlrunai/user-api/internal/service"
)

type creditsResp struct {
	Wallet service.Wallet      `json:"wallet"`
	Entry  service.LedgerEntry `json:"entry"`
}

// TestBootstrapAndCredits covers scenario 2: super_admin bootstrap, credit grant
// idempotency, negative adjust guard, wallet/ledger inspection and the internal
// user status/role guards.
func TestBootstrapAndCredits(t *testing.T) {
	e := newTestEnv(t)

	// --- bootstrap super_admin -------------------------------------------------
	e.Cfg.AdminEmail = "Admin@MLRunAI.local"
	e.Cfg.AdminPassword = "AdminPass123"
	if err := e.Svc.BootstrapAdmin(e.ctx()); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	var (
		adminID    string
		adminEmail string
		verified   bool
		role       string
		status     string
		userCount  int
	)
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT count(*) OVER (), id::text, email, email_verified_at IS NOT NULL, role, status
		FROM users WHERE role = 'super_admin'`).Scan(&userCount, &adminID, &adminEmail, &verified, &role, &status); err != nil {
		t.Fatalf("query bootstrapped admin: %v", err)
	}
	if adminEmail != "admin@mlrunai.local" || !verified || role != "super_admin" || status != "active" {
		t.Fatalf("unexpected admin row: email=%s verified=%v role=%s status=%s", adminEmail, verified, role, status)
	}
	var walletCount, projectCount int
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM wallets WHERE user_id = $1`, adminID).Scan(&walletCount); err != nil {
		t.Fatalf("count admin wallet: %v", err)
	}
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM projects WHERE user_id = $1 AND is_default`, adminID).Scan(&projectCount); err != nil {
		t.Fatalf("count admin default project: %v", err)
	}
	if walletCount != 1 || projectCount != 1 {
		t.Fatalf("expected 1 wallet and 1 default project for admin, got %d and %d", walletCount, projectCount)
	}

	// Idempotent: second call does nothing.
	if err := e.Svc.BootstrapAdmin(e.ctx()); err != nil {
		t.Fatalf("second bootstrap: %v", err)
	}
	var total int
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM users`).Scan(&total); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected still 1 user after re-bootstrap, got %d", total)
	}
	// Changing admin config does not create another super_admin.
	e.Cfg.AdminEmail = "other-admin@mlrunai.local"
	if err := e.Svc.BootstrapAdmin(e.ctx()); err != nil {
		t.Fatalf("bootstrap with existing super_admin: %v", err)
	}
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM users WHERE role = 'super_admin'`).Scan(&total); err != nil {
		t.Fatalf("count super admins: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected 1 super_admin, got %d", total)
	}
	// No credentials configured => no-op.
	e.Cfg.AdminEmail = ""
	e.Cfg.AdminPassword = ""
	if err := e.Svc.BootstrapAdmin(e.ctx()); err != nil {
		t.Fatalf("bootstrap without creds: %v", err)
	}

	// Admin can log in directly (verified) and sees a default project.
	adminToken, adminUser := e.login("admin@mlrunai.local", "AdminPass123")
	if adminUser.Role != "super_admin" || adminUser.ID != adminID {
		t.Fatalf("unexpected admin login: %+v", adminUser)
	}
	var projects struct {
		Items []service.Project `json:"items"`
		Total int               `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/projects", adminToken, nil, nil).expect(t, http.StatusOK).decode(t, &projects)
	if projects.Total != 1 || len(projects.Items) != 1 || !projects.Items[0].IsDefault {
		t.Fatalf("expected one default project for admin: %+v", projects)
	}

	// --- user setup ------------------------------------------------------------
	daveToken, dave := e.signup("dave@example.com")
	if dave.Role != "user" || dave.Status != "active" {
		t.Fatalf("unexpected dave: %+v", dave)
	}

	// --- internal token guard --------------------------------------------------
	e.do(http.MethodPost, "/internal/users/"+dave.ID+"/credits", "", map[string]any{
		"amount_micros": 1000, "kind": "grant", "idempotency_key": "no-token",
	}, nil).expectErr(t, http.StatusUnauthorized, "UNAUTHORIZED")
	e.do(http.MethodPost, "/internal/users/"+dave.ID+"/credits", "", map[string]any{
		"amount_micros": 1000, "kind": "grant", "idempotency_key": "bad-token",
	}, map[string]string{"X-Internal-Token": "wrong-token"}).expectErr(t, http.StatusUnauthorized, "UNAUTHORIZED")

	// --- credit grant + idempotency -------------------------------------------
	var granted creditsResp
	e.credit(dave.ID, 500000, "grant", "welcome grant", "grant-1", adminID).
		expect(t, http.StatusCreated).decode(t, &granted)
	if granted.Wallet.AvailableMicros != 500000 || granted.Wallet.FrozenMicros != 0 {
		t.Fatalf("unexpected wallet after grant: %+v", granted.Wallet)
	}
	if granted.Entry.Type != "grant" || granted.Entry.AvailableDeltaMicros != 500000 ||
		granted.Entry.FrozenDeltaMicros != 0 || granted.Entry.BalanceAfterAvailable != 500000 ||
		granted.Entry.ReferenceType != "manual" || granted.Entry.Note != "welcome grant" {
		t.Fatalf("unexpected grant entry: %+v", granted.Entry)
	}

	var replayed creditsResp
	e.credit(dave.ID, 500000, "grant", "welcome grant", "grant-1", adminID).
		expect(t, http.StatusOK).decode(t, &replayed)
	if replayed.Entry.ID != granted.Entry.ID {
		t.Fatalf("replayed entry id differs: %s vs %s", replayed.Entry.ID, granted.Entry.ID)
	}
	if replayed.Wallet.AvailableMicros != 500000 {
		t.Fatalf("replay must not change wallet: %+v", replayed.Wallet)
	}
	// Replay with a different amount still returns the original entry (key wins).
	var replayDiff creditsResp
	e.credit(dave.ID, 999999, "grant", "different", "grant-1", adminID).
		expect(t, http.StatusOK).decode(t, &replayDiff)
	if replayDiff.Entry.ID != granted.Entry.ID || replayDiff.Wallet.AvailableMicros != 500000 {
		t.Fatalf("idempotency key must map to original entry: %+v", replayDiff)
	}

	// Same idempotency key for a different account is rejected.
	var secondUser struct {
		User service.User `json:"user"`
	}
	reg := e.register("erin@example.com", defaultPassword, "Erin")
	e.verifyEmail("erin@example.com", reg.DevVerificationCode)
	secondUser.User = reg.User
	e.credit(secondUser.User.ID, 1000, "grant", "x", "grant-1", "").
		expectErr(t, http.StatusConflict, "IDEMPOTENCY_CONFLICT")

	// Validation on credits payloads.
	e.credit(dave.ID, 1000, "grant", "x", "", "").expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.credit(dave.ID, 0, "grant", "x", "k-zero", "").expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.credit(dave.ID, -5, "grant", "x", "k-neg", "").expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.credit(dave.ID, 1000, "settle", "x", "k-kind", "").expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.credit(dave.ID, 0, "adjust", "x", "k-adj-zero", "").expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.credit(dave.ID, 1000, "grant", "x", "k-actor", "00000000-0000-0000-0000-000000000000").
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.credit("00000000-0000-0000-0000-000000000000", 1000, "grant", "x", "k-missing", "").
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPost, "/internal/users/not-a-uuid/credits", "", map[string]any{
		"amount_micros": 1000, "kind": "grant", "idempotency_key": "k-badid",
	}, map[string]string{"X-Internal-Token": e.Cfg.InternalAPIToken}).expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- adjust negative guard -------------------------------------------------
	e.credit(dave.ID, -600000, "adjust", "too much", "adj-neg-fail", adminID).
		expectErr(t, http.StatusUnprocessableEntity, "INSUFFICIENT_FUNDS_FOR_ADJUST")
	if w := e.wallet(daveToken); w.AvailableMicros != 500000 || w.FrozenMicros != 0 {
		t.Fatalf("failed adjust must not change wallet: %+v", w)
	}
	// Positive adjust then negative adjust.
	var adjPlus creditsResp
	e.credit(dave.ID, 100000, "adjust", "bonus", "adj-plus", adminID).
		expect(t, http.StatusCreated).decode(t, &adjPlus)
	if adjPlus.Wallet.AvailableMicros != 600000 || adjPlus.Entry.Type != "adjust" || adjPlus.Entry.AvailableDeltaMicros != 100000 {
		t.Fatalf("unexpected adjust+: %+v", adjPlus)
	}
	var adjMinus creditsResp
	e.credit(dave.ID, -100000, "adjust", "correction", "adj-minus", adminID).
		expect(t, http.StatusCreated).decode(t, &adjMinus)
	if adjMinus.Wallet.AvailableMicros != 500000 || adjMinus.Entry.Type != "adjust" || adjMinus.Entry.AvailableDeltaMicros != -100000 {
		t.Fatalf("unexpected adjust-: %+v", adjMinus)
	}
	// Negative adjust to exactly zero is allowed.
	e.credit(dave.ID, -500000, "adjust", "drain", "adj-drain", adminID).
		expect(t, http.StatusCreated)
	e.credit(dave.ID, 500000, "grant", "refill", "grant-refill", adminID).
		expect(t, http.StatusCreated)

	// --- wallet & ledger -------------------------------------------------------
	if w := e.wallet(daveToken); w.AvailableMicros != 500000 || w.FrozenMicros != 0 || w.Currency != "USD" {
		t.Fatalf("unexpected wallet: %+v", w)
	}
	entries := e.ledger(daveToken)
	if len(entries) != 5 {
		t.Fatalf("expected 5 ledger entries, got %d: %+v", len(entries), entries)
	}
	// Newest first: refill, drain, correction, bonus, welcome grant, ...
	if entries[0].Type != "grant" || entries[0].AvailableDeltaMicros != 500000 ||
		entries[0].BalanceAfterAvailable != 500000 || entries[0].Note != "refill" {
		t.Fatalf("unexpected newest entry: %+v", entries[0])
	}
	if entries[1].Type != "adjust" || entries[1].AvailableDeltaMicros != -500000 || entries[1].BalanceAfterAvailable != 0 {
		t.Fatalf("unexpected drain entry: %+v", entries[1])
	}
	if entries[2].BalanceAfterAvailable != 500000 || entries[2].AvailableDeltaMicros != -100000 {
		t.Fatalf("unexpected correction entry: %+v", entries[2])
	}

	var page struct {
		Items    []service.LedgerEntry `json:"items"`
		Total    int                   `json:"total"`
		Page     int                   `json:"page"`
		PageSize int                   `json:"page_size"`
	}
	e.do(http.MethodGet, "/api/web/wallet/ledger?page=2&page_size=2", daveToken, nil, nil).
		expect(t, http.StatusOK).decode(t, &page)
	if page.Total != 5 || page.Page != 2 || page.PageSize != 2 || len(page.Items) != 2 {
		t.Fatalf("unexpected ledger page: %+v", page)
	}
	if page.Items[0].Note != "correction" || page.Items[1].Note != "bonus" {
		t.Fatalf("unexpected page 2 entries: %+v", page.Items)
	}
	// Clamp page_size to 100 and default invalid page params.
	e.do(http.MethodGet, "/api/web/wallet/ledger?page=0&page_size=999", daveToken, nil, nil).
		expect(t, http.StatusOK).decode(t, &page)
	if page.Page != 1 || page.PageSize != 100 || len(page.Items) != 5 {
		t.Fatalf("unexpected clamped page: page=%d size=%d items=%d", page.Page, page.PageSize, len(page.Items))
	}

	// --- internal user status guards ------------------------------------------
	internalPost := func(path string, body map[string]any) apiResp {
		return e.do(http.MethodPost, path, "", body, map[string]string{"X-Internal-Token": e.Cfg.InternalAPIToken})
	}
	internalPost("/internal/users/"+adminID+"/status", map[string]any{"status": "disabled"}).
		expectErr(t, http.StatusForbidden, "FORBIDDEN_TARGET")
	internalPost("/internal/users/"+dave.ID+"/status", map[string]any{"status": "banned"}).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	internalPost("/internal/users/not-a-uuid/status", map[string]any{"status": "disabled"}).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	internalPost("/internal/users/00000000-0000-0000-0000-000000000000/status", map[string]any{"status": "disabled"}).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	var statusOut struct {
		User service.User `json:"user"`
	}
	internalPost("/internal/users/"+dave.ID+"/status", map[string]any{"status": "disabled"}).
		expect(t, http.StatusOK).decode(t, &statusOut)
	if statusOut.User.Status != "disabled" {
		t.Fatalf("expected dave disabled: %+v", statusOut.User)
	}
	e.do(http.MethodGet, "/api/web/me", daveToken, nil, nil).expectErr(t, http.StatusForbidden, "ACCOUNT_DISABLED")
	e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "dave@example.com", "password": defaultPassword,
	}, nil).expectErr(t, http.StatusForbidden, "ACCOUNT_DISABLED")
	internalPost("/internal/users/"+dave.ID+"/status", map[string]any{"status": "active"}).
		expect(t, http.StatusOK).decode(t, &statusOut)
	if statusOut.User.Status != "active" {
		t.Fatalf("expected dave active: %+v", statusOut.User)
	}
	e.do(http.MethodGet, "/api/web/me", daveToken, nil, nil).expect(t, http.StatusOK)

	// --- internal role guards --------------------------------------------------
	internalPost("/internal/users/"+adminID+"/role", map[string]any{"role": "admin"}).
		expectErr(t, http.StatusConflict, "LAST_SUPER_ADMIN")
	internalPost("/internal/users/"+adminID+"/role", map[string]any{"role": "super_admin"}).
		expect(t, http.StatusOK).decode(t, &statusOut)
	if statusOut.User.Role != "super_admin" {
		t.Fatalf("keeping super_admin should succeed")
	}
	internalPost("/internal/users/"+dave.ID+"/role", map[string]any{"role": "owner"}).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	internalPost("/internal/users/not-a-uuid/role", map[string]any{"role": "admin"}).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	internalPost("/internal/users/00000000-0000-0000-0000-000000000000/role", map[string]any{"role": "admin"}).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// Promote dave to admin, then to super_admin; then both demotions are valid.
	internalPost("/internal/users/"+dave.ID+"/role", map[string]any{"role": "admin"}).
		expect(t, http.StatusOK).decode(t, &statusOut)
	if statusOut.User.Role != "admin" {
		t.Fatalf("expected dave admin: %+v", statusOut.User)
	}
	internalPost("/internal/users/"+dave.ID+"/role", map[string]any{"role": "super_admin"}).
		expect(t, http.StatusOK).decode(t, &statusOut)
	if statusOut.User.Role != "super_admin" {
		t.Fatalf("expected dave super_admin: %+v", statusOut.User)
	}
	// Demote dave (one super_admin remains).
	internalPost("/internal/users/"+dave.ID+"/role", map[string]any{"role": "user"}).
		expect(t, http.StatusOK).decode(t, &statusOut)
	if statusOut.User.Role != "user" {
		t.Fatalf("expected dave demoted to user: %+v", statusOut.User)
	}
	// Demote admin with dave promoted back: allowed because two exist.
	internalPost("/internal/users/"+dave.ID+"/role", map[string]any{"role": "super_admin"}).
		expect(t, http.StatusOK)
	internalPost("/internal/users/"+adminID+"/role", map[string]any{"role": "admin"}).
		expect(t, http.StatusOK).decode(t, &statusOut)
	if statusOut.User.Role != "admin" {
		t.Fatalf("expected original admin demoted to admin: %+v", statusOut.User)
	}
	// Now dave is the last super_admin and cannot be demoted.
	internalPost("/internal/users/"+dave.ID+"/role", map[string]any{"role": "admin"}).
		expectErr(t, http.StatusConflict, "LAST_SUPER_ADMIN")
}
