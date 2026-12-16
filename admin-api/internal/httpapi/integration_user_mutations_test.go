package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func decodeDataMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Data == nil {
		t.Fatalf("response is not a data envelope: %s", raw)
	}
	return env.Data
}

func assertInternalCall(t *testing.T, rec recordedRequest, method, path, actorID string) {
	t.Helper()
	if rec.Method != method {
		t.Fatalf("internal method = %q, want %q", rec.Method, method)
	}
	if rec.Path != path {
		t.Fatalf("internal path = %q, want %q", rec.Path, path)
	}
	if rec.Token != "test-internal-token" {
		t.Fatalf("X-Internal-Token = %q, want test-internal-token", rec.Token)
	}
	if actorID != "" && rec.Body["actor_id"] != actorID {
		t.Fatalf("internal body actor_id = %v, want %s", rec.Body["actor_id"], actorID)
	}
}

func TestIntegrationUserCredits(t *testing.T) {
	e := newTestEnv(t)
	adminID, token := e.adminUser()
	targetID := e.createUser("target@example.com", "Target User", "user", "active", true)

	// ---- Valid grant (positive) -------------------------------------------------
	status, raw := e.do("POST", "/api/admin/users/"+targetID+"/credits", token, map[string]any{
		"amount_micros":   500000,
		"kind":            "grant",
		"note":            "welcome credit",
		"idempotency_key": "idem-1",
	})
	if status != http.StatusOK {
		t.Fatalf("grant status = %d, want 200 (body=%s)", status, raw)
	}
	data := decodeDataMap(t, raw)
	entry, _ := data["entry"].(map[string]any)
	if entry["id"] != "entry-1" || entry["type"] != "grant" || entry["user_id"] != targetID {
		t.Fatalf("forwarded grant data = %s", raw)
	}
	if e.internal.count() != 1 {
		t.Fatalf("internal calls = %d, want 1", e.internal.count())
	}
	rec := e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/users/"+targetID+"/credits", adminID)
	if got := jsonInt(t, rec.Body["amount_micros"]); got != 500000 {
		t.Fatalf("forwarded amount_micros = %d, want 500000", got)
	}
	if rec.Body["kind"] != "grant" || rec.Body["note"] != "welcome credit" || rec.Body["idempotency_key"] != "idem-1" {
		t.Fatalf("forwarded body = %v", rec.Body)
	}

	if got := e.auditCount("user.credits", targetID); got != 1 {
		t.Fatalf("user.credits audit rows = %d, want 1", got)
	}
	audit := e.latestAudit("user.credits")
	if audit.ActorUserID == nil || *audit.ActorUserID != adminID || audit.ActorEmail != "admin@test.local" {
		t.Fatalf("audit actor = %+v", audit)
	}
	if audit.TargetType != "user" || audit.TargetID != targetID {
		t.Fatalf("audit target = %+v", audit)
	}
	meta := mustDecodeMap(t, audit.Metadata)
	if meta["email"] != "target@example.com" || meta["kind"] != "grant" || meta["note"] != "welcome credit" || meta["idempotency_key"] != "idem-1" {
		t.Fatalf("audit metadata = %s", audit.Metadata)
	}
	if got := jsonInt(t, meta["amount_micros"]); got != 500000 {
		t.Fatalf("audit amount_micros = %d, want 500000", got)
	}

	// ---- Valid adjust (negative amount allowed) --------------------------------
	status, raw = e.do("POST", "/api/admin/users/"+targetID+"/credits", token, map[string]any{
		"amount_micros":   -250000,
		"kind":            "adjust",
		"note":            "correction",
		"idempotency_key": "idem-2",
	})
	if status != http.StatusOK {
		t.Fatalf("adjust status = %d, want 200 (body=%s)", status, raw)
	}
	data = decodeDataMap(t, raw)
	entry, _ = data["entry"].(map[string]any)
	if entry["type"] != "adjust" {
		t.Fatalf("forwarded adjust data = %s", raw)
	}
	rec = e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/users/"+targetID+"/credits", adminID)
	if got := jsonInt(t, rec.Body["amount_micros"]); got != -250000 {
		t.Fatalf("forwarded adjust amount = %d, want -250000", got)
	}
	if rec.Body["kind"] != "adjust" || rec.Body["note"] != "correction" || rec.Body["idempotency_key"] != "idem-2" {
		t.Fatalf("forwarded adjust body = %v", rec.Body)
	}
	if got := e.auditCount("user.credits", targetID); got != 2 {
		t.Fatalf("user.credits audit rows = %d, want 2", got)
	}

	// ---- Client-side validation: never calls user-api, never audits -------------
	e.internal.reset()
	base := func() map[string]any {
		return map[string]any{
			"amount_micros": 1000, "kind": "grant", "note": "n", "idempotency_key": "k1",
		}
	}
	invalid := []struct {
		name   string
		mutate func(m map[string]any)
	}{
		{"missing idempotency_key", func(m map[string]any) { delete(m, "idempotency_key") }},
		{"blank idempotency_key", func(m map[string]any) { m["idempotency_key"] = "   " }},
		{"long idempotency_key", func(m map[string]any) { m["idempotency_key"] = strings.Repeat("a", 201) }},
		{"missing amount", func(m map[string]any) { delete(m, "amount_micros") }},
		{"zero amount", func(m map[string]any) { m["amount_micros"] = 0 }},
		{"fractional amount", func(m map[string]any) { m["amount_micros"] = 1.5 }},
		{"string amount", func(m map[string]any) { m["amount_micros"] = "100" }},
		{"missing kind", func(m map[string]any) { delete(m, "kind") }},
		{"invalid kind", func(m map[string]any) { m["kind"] = "refund" }},
		{"grant negative", func(m map[string]any) { m["amount_micros"] = -100 }},
		{"adjust missing note", func(m map[string]any) {
			m["kind"] = "adjust"
			delete(m, "note")
		}},
		{"adjust blank note", func(m map[string]any) {
			m["kind"] = "adjust"
			m["note"] = "   "
		}},
		{"adjust long note", func(m map[string]any) {
			m["kind"] = "adjust"
			m["note"] = strings.Repeat("n", 1001)
		}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			body := base()
			tc.mutate(body)
			e.expectError("POST", "/api/admin/users/"+targetID+"/credits", token, body, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
	// Missing body.
	e.expectError("POST", "/api/admin/users/"+targetID+"/credits", token, nil, http.StatusBadRequest, "VALIDATION_ERROR")

	// Unknown / malformed target ids → 404 without calling user-api.
	validBody := map[string]any{"amount_micros": 1000, "kind": "grant", "note": "n", "idempotency_key": "k-404"}
	e.expectError("POST", "/api/admin/users/"+missingUUID+"/credits", token, validBody, http.StatusNotFound, "NOT_FOUND")
	e.expectError("POST", "/api/admin/users/not-a-uuid/credits", token, validBody, http.StatusNotFound, "NOT_FOUND")

	if e.internal.count() != 0 {
		t.Fatalf("validation/404 paths called user-api %d times", e.internal.count())
	}
	if got := e.auditCount("user.credits", targetID); got != 2 {
		t.Fatalf("failed credits wrote audit rows: %d, want 2", got)
	}

	// ---- Downstream error forwarding (status + body verbatim) ------------------
	const idemConflict = `{"error":{"code":"IDEMPOTENCY_CONFLICT","message":"duplicate idempotency key"}}`
	e.internal.setResponder(errorResponder(http.StatusConflict, idemConflict))
	status, raw = e.do("POST", "/api/admin/users/"+targetID+"/credits", token, map[string]any{
		"amount_micros": 5000, "kind": "grant", "note": "n", "idempotency_key": "idem-dup",
	})
	if status != http.StatusConflict {
		t.Fatalf("forwarded conflict status = %d, want 409 (body=%s)", status, raw)
	}
	if strings.TrimSpace(string(raw)) != idemConflict {
		t.Fatalf("forwarded conflict body = %s, want %s", raw, idemConflict)
	}
	rec = e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/users/"+targetID+"/credits", adminID)
	if rec.Body["idempotency_key"] != "idem-dup" {
		t.Fatalf("forwarded body on conflict = %v", rec.Body)
	}

	const insufficient = `{"error":{"code":"INSUFFICIENT_FUNDS","message":"balance cannot go negative"}}`
	e.internal.setResponder(errorResponder(http.StatusUnprocessableEntity, insufficient))
	status, raw = e.do("POST", "/api/admin/users/"+targetID+"/credits", token, map[string]any{
		"amount_micros": -900000, "kind": "adjust", "note": "fix", "idempotency_key": "idem-neg",
	})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("forwarded 422 status = %d, want 422 (body=%s)", status, raw)
	}
	if strings.TrimSpace(string(raw)) != insufficient {
		t.Fatalf("forwarded 422 body = %s, want %s", raw, insufficient)
	}

	// Malformed non-2xx body cannot be forwarded → 502 UPSTREAM_ERROR.
	e.internal.setResponder(errorResponder(http.StatusInternalServerError, "boom"))
	e.expectError("POST", "/api/admin/users/"+targetID+"/credits", token, map[string]any{
		"amount_micros": 1000, "kind": "grant", "note": "n", "idempotency_key": "idem-500",
	}, http.StatusBadGateway, "UPSTREAM_ERROR")

	// Invalid 2xx body → 502 UPSTREAM_ERROR.
	e.internal.setResponder(errorResponder(http.StatusOK, "not-json"))
	e.expectError("POST", "/api/admin/users/"+targetID+"/credits", token, map[string]any{
		"amount_micros": 1000, "kind": "grant", "note": "n", "idempotency_key": "idem-ok-bad",
	}, http.StatusBadGateway, "UPSTREAM_ERROR")

	// None of the failures wrote a success audit row.
	if got := e.auditCount("user.credits", targetID); got != 2 {
		t.Fatalf("failures wrote audit rows: user.credits = %d, want 2", got)
	}
}

func TestIntegrationUserStatus(t *testing.T) {
	e := newTestEnv(t)
	superID, superToken := e.superAdmin()
	adminID, adminToken := e.adminUser()
	targetID := e.createUser("target@example.com", "Target User", "user", "active", true)

	// ---- Admin disables a regular user ------------------------------------------
	status, raw := e.do("PATCH", "/api/admin/users/"+targetID+"/status", adminToken, map[string]any{"status": "disabled"})
	if status != http.StatusOK {
		t.Fatalf("admin disable status = %d, want 200 (body=%s)", status, raw)
	}
	if data := decodeDataMap(t, raw); data == nil {
		t.Fatalf("missing forwarded data")
	}
	if e.internal.count() != 1 {
		t.Fatalf("internal calls = %d, want 1", e.internal.count())
	}
	rec := e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/users/"+targetID+"/status", "")
	if rec.Body["status"] != "disabled" || len(rec.Body) != 1 {
		t.Fatalf("forwarded status body = %v", rec.Body)
	}

	if got := e.auditCount("user.status", targetID); got != 1 {
		t.Fatalf("user.status audit rows = %d, want 1", got)
	}
	audit := e.latestAudit("user.status")
	if audit.ActorUserID == nil || *audit.ActorUserID != adminID || audit.ActorEmail != "admin@test.local" || audit.TargetType != "user" || audit.TargetID != targetID {
		t.Fatalf("user.status audit = %+v", audit)
	}
	meta := mustDecodeMap(t, audit.Metadata)
	if meta["email"] != "target@example.com" || meta["from"] != "active" || meta["to"] != "disabled" {
		t.Fatalf("user.status audit metadata = %s", audit.Metadata)
	}

	// Admin re-enables the regular user.
	e.doOK("PATCH", "/api/admin/users/"+targetID+"/status", adminToken, map[string]any{"status": "active"}, http.StatusOK, nil)
	if got := e.auditCount("user.status", targetID); got != 2 {
		t.Fatalf("user.status audit rows = %d, want 2", got)
	}

	// ---- Super admin may modify an admin ---------------------------------------
	e.doOK("PATCH", "/api/admin/users/"+adminID+"/status", superToken, map[string]any{"status": "disabled"}, http.StatusOK, nil)
	rec = e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/users/"+adminID+"/status", "")
	if rec.Body["status"] != "disabled" {
		t.Fatalf("forwarded admin status body = %v", rec.Body)
	}
	if got := e.auditCount("user.status", adminID); got != 1 {
		t.Fatalf("admin target user.status audit rows = %d, want 1", got)
	}
	superAudit := e.latestAudit("user.status")
	if superAudit.ActorUserID == nil || *superAudit.ActorUserID != superID {
		t.Fatalf("super audit actor = %+v", superAudit)
	}

	// ---- Target guards (no internal calls, no audit) ---------------------------
	callsBefore := e.internal.count()
	// Admin cannot modify a super_admin.
	e.expectError("PATCH", "/api/admin/users/"+superID+"/status", adminToken, map[string]any{"status": "disabled"}, http.StatusForbidden, "FORBIDDEN_TARGET")
	// Admin cannot disable self.
	e.expectError("PATCH", "/api/admin/users/"+adminID+"/status", adminToken, map[string]any{"status": "disabled"}, http.StatusForbidden, "FORBIDDEN_TARGET")
	// Super admin cannot disable self.
	e.expectError("PATCH", "/api/admin/users/"+superID+"/status", superToken, map[string]any{"status": "disabled"}, http.StatusForbidden, "FORBIDDEN_TARGET")
	if e.internal.count() != callsBefore {
		t.Fatalf("guard failures called user-api: calls %d -> %d", callsBefore, e.internal.count())
	}
	if got := e.auditCount("user.status", ""); got != 3 {
		t.Fatalf("guard failures wrote audit rows: user.status = %d, want 3", got)
	}

	// ---- Validation and 404 -----------------------------------------------------
	e.expectError("PATCH", "/api/admin/users/"+targetID+"/status", adminToken, map[string]any{"status": "banned"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/users/"+targetID+"/status", adminToken, map[string]any{"status": "  "}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/users/"+targetID+"/status", adminToken, map[string]any{}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/users/"+missingUUID+"/status", superToken, map[string]any{"status": "disabled"}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PATCH", "/api/admin/users/not-a-uuid/status", superToken, map[string]any{"status": "disabled"}, http.StatusNotFound, "NOT_FOUND")
	if e.internal.count() != callsBefore {
		t.Fatalf("validation/404 paths called user-api")
	}
	if got := e.auditCount("user.status", ""); got != 3 {
		t.Fatalf("validation failures wrote audit rows: user.status = %d, want 3", got)
	}

	// ---- Downstream error forwarded, no success audit --------------------------
	const lastAdmin = `{"error":{"code":"LAST_ACTIVE_ADMIN","message":"cannot disable the last active admin"}}`
	e.internal.setResponder(errorResponder(http.StatusConflict, lastAdmin))
	status, raw = e.do("PATCH", "/api/admin/users/"+targetID+"/status", adminToken, map[string]any{"status": "disabled"})
	if status != http.StatusConflict {
		t.Fatalf("forwarded status error = %d, want 409 (body=%s)", status, raw)
	}
	if strings.TrimSpace(string(raw)) != lastAdmin {
		t.Fatalf("forwarded body = %s, want %s", raw, lastAdmin)
	}
	if got := e.auditCount("user.status", ""); got != 3 {
		t.Fatalf("downstream failure wrote audit row: user.status = %d, want 3", got)
	}
}

func TestIntegrationUserRole(t *testing.T) {
	e := newTestEnv(t)
	superID, superToken := e.superAdmin()
	_, adminToken := e.adminUser()
	targetID := e.createUser("target@example.com", "Target User", "user", "active", true)

	// ---- Only super_admin may change roles --------------------------------------
	e.expectError("PATCH", "/api/admin/users/"+targetID+"/role", adminToken, map[string]any{"role": "admin"}, http.StatusForbidden, "FORBIDDEN")
	if e.internal.count() != 0 {
		t.Fatalf("non-super role change called user-api")
	}
	if got := e.auditCount("user.role", ""); got != 0 {
		t.Fatalf("non-super role change wrote audit row")
	}

	// ---- Super admin promotes a user --------------------------------------------
	status, raw := e.do("PATCH", "/api/admin/users/"+targetID+"/role", superToken, map[string]any{"role": "admin"})
	if status != http.StatusOK {
		t.Fatalf("promote status = %d, want 200 (body=%s)", status, raw)
	}
	_ = decodeDataMap(t, raw)
	if e.internal.count() != 1 {
		t.Fatalf("internal calls = %d, want 1", e.internal.count())
	}
	rec := e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/users/"+targetID+"/role", "")
	if rec.Body["role"] != "admin" || len(rec.Body) != 1 {
		t.Fatalf("forwarded role body = %v", rec.Body)
	}
	if got := e.auditCount("user.role", targetID); got != 1 {
		t.Fatalf("user.role audit rows = %d, want 1", got)
	}
	audit := e.latestAudit("user.role")
	if audit.ActorUserID == nil || *audit.ActorUserID != superID || audit.ActorEmail != "super@test.local" || audit.TargetType != "user" || audit.TargetID != targetID {
		t.Fatalf("user.role audit = %+v", audit)
	}
	meta := mustDecodeMap(t, audit.Metadata)
	if meta["email"] != "target@example.com" || meta["from"] != "user" || meta["to"] != "admin" {
		t.Fatalf("user.role audit metadata = %s", audit.Metadata)
	}

	// ---- Cannot modify own role -------------------------------------------------
	e.expectError("PATCH", "/api/admin/users/"+superID+"/role", superToken, map[string]any{"role": "admin"}, http.StatusBadRequest, "CANNOT_MODIFY_SELF")
	if e.internal.count() != 1 {
		t.Fatalf("self role change called user-api")
	}

	// Promote to super_admin.
	e.doOK("PATCH", "/api/admin/users/"+targetID+"/role", superToken, map[string]any{"role": "super_admin"}, http.StatusOK, nil)
	rec = e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/users/"+targetID+"/role", "")
	if rec.Body["role"] != "super_admin" {
		t.Fatalf("forwarded role body = %v", rec.Body)
	}
	if got := e.auditCount("user.role", targetID); got != 2 {
		t.Fatalf("user.role audit rows = %d, want 2", got)
	}
	latest := e.latestAudit("user.role")
	meta = mustDecodeMap(t, latest.Metadata)
	// The fake user-api does not persist the previous promotion, so the DB role
	// is still "user" when the second change is audited.
	if meta["from"] != "user" || meta["to"] != "super_admin" {
		t.Fatalf("second user.role metadata = %s", latest.Metadata)
	}

	// ---- Validation and 404 -------------------------------------------------------
	e.expectError("PATCH", "/api/admin/users/"+targetID+"/role", superToken, map[string]any{"role": "root"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/users/"+targetID+"/role", superToken, map[string]any{}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/users/"+missingUUID+"/role", superToken, map[string]any{"role": "user"}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PATCH", "/api/admin/users/not-a-uuid/role", superToken, map[string]any{"role": "user"}, http.StatusNotFound, "NOT_FOUND")
	if e.internal.count() != 2 {
		t.Fatalf("validation/404 paths called user-api: count = %d", e.internal.count())
	}
	if got := e.auditCount("user.role", ""); got != 2 {
		t.Fatalf("validation failures wrote audit rows: user.role = %d, want 2", got)
	}

	// ---- Downstream error forwarded -----------------------------------------------
	const lastSuper = `{"error":{"code":"FORBIDDEN","message":"cannot demote the last super_admin"}}`
	e.internal.setResponder(errorResponder(http.StatusForbidden, lastSuper))
	status, raw = e.do("PATCH", "/api/admin/users/"+targetID+"/role", superToken, map[string]any{"role": "user"})
	if status != http.StatusForbidden {
		t.Fatalf("forwarded role error = %d, want 403 (body=%s)", status, raw)
	}
	if strings.TrimSpace(string(raw)) != lastSuper {
		t.Fatalf("forwarded body = %s, want %s", raw, lastSuper)
	}
	if got := e.auditCount("user.role", ""); got != 2 {
		t.Fatalf("downstream failure wrote audit row: user.role = %d, want 2", got)
	}
}

func TestIntegrationTaskResolve(t *testing.T) {
	e := newTestEnv(t)
	adminID, token := e.adminUser()
	targetID := e.createUser("target@example.com", "Target User", "user", "active", true)
	modelID, versionID := e.seededVersion("google-imagen")
	taskID := e.insertTask(taskFixture{
		UserID:      targetID,
		Modality:    "image",
		Status:      "failed",
		ModelID:     modelID,
		VersionID:   versionID,
		Prompt:      "a cat",
		PriceMicros: 40000,
		CreatedAt:   time.Now().UTC(),
	})

	// ---- refund with note ---------------------------------------------------------
	status, raw := e.do("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{
		"action": "refund",
		"note":   "provider failed upstream",
	})
	if status != http.StatusOK {
		t.Fatalf("resolve refund status = %d, want 200 (body=%s)", status, raw)
	}
	data := decodeDataMap(t, raw)
	if data["id"] != taskID || data["action"] != "refund" {
		t.Fatalf("forwarded resolve data = %s", raw)
	}
	if e.internal.count() != 1 {
		t.Fatalf("internal calls = %d, want 1", e.internal.count())
	}
	rec := e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/tasks/"+taskID+"/resolve", adminID)
	if rec.Body["action"] != "refund" || rec.Body["note"] != "provider failed upstream" || len(rec.Body) != 3 {
		t.Fatalf("forwarded resolve body = %v", rec.Body)
	}
	if got := e.auditCount("task.resolve", taskID); got != 1 {
		t.Fatalf("task.resolve audit rows = %d, want 1", got)
	}
	audit := e.latestAudit("task.resolve")
	if audit.ActorUserID == nil || *audit.ActorUserID != adminID || audit.ActorEmail != "admin@test.local" || audit.TargetType != "task" || audit.TargetID != taskID {
		t.Fatalf("task.resolve audit = %+v", audit)
	}
	meta := mustDecodeMap(t, audit.Metadata)
	if meta["action"] != "refund" || meta["note"] != "provider failed upstream" {
		t.Fatalf("task.resolve metadata = %s", audit.Metadata)
	}

	// ---- write_off without note ----------------------------------------------------
	e.doOK("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{"action": "write_off"}, http.StatusOK, nil)
	rec = e.internal.last()
	assertInternalCall(t, rec, http.MethodPost, "/internal/tasks/"+taskID+"/resolve", adminID)
	if rec.Body["action"] != "write_off" || rec.Body["note"] != "" || len(rec.Body) != 3 {
		t.Fatalf("forwarded write_off body = %v", rec.Body)
	}
	if got := e.auditCount("task.resolve", taskID); got != 2 {
		t.Fatalf("task.resolve audit rows = %d, want 2", got)
	}
	meta = mustDecodeMap(t, e.latestAudit("task.resolve").Metadata)
	if meta["action"] != "write_off" {
		t.Fatalf("write_off metadata = %v", meta)
	}
	if _, hasNote := meta["note"]; hasNote {
		t.Fatalf("write_off metadata should omit empty note: %v", meta)
	}

	// ---- Validation and 404 ---------------------------------------------------------
	e.expectError("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{"action": "cancel"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{"action": "  "}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{"action": "refund", "note": strings.Repeat("n", 1001)}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("POST", "/api/admin/tasks/"+missingUUID+"/resolve", token, map[string]any{"action": "refund"}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("POST", "/api/admin/tasks/not-a-uuid/resolve", token, map[string]any{"action": "refund"}, http.StatusNotFound, "NOT_FOUND")
	if e.internal.count() != 2 {
		t.Fatalf("validation/404 paths called user-api: count = %d", e.internal.count())
	}
	if got := e.auditCount("task.resolve", ""); got != 2 {
		t.Fatalf("validation failures wrote audit rows: task.resolve = %d, want 2", got)
	}

	// ---- Downstream error forwarded, no audit ---------------------------------------
	const notResolvable = `{"error":{"code":"TASK_NOT_RESOLVABLE","message":"task is already succeeded"}}`
	e.internal.setResponder(errorResponder(http.StatusConflict, notResolvable))
	status, raw = e.do("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{"action": "refund"})
	if status != http.StatusConflict {
		t.Fatalf("forwarded resolve error = %d, want 409 (body=%s)", status, raw)
	}
	if strings.TrimSpace(string(raw)) != notResolvable {
		t.Fatalf("forwarded body = %s, want %s", raw, notResolvable)
	}
	if got := e.auditCount("task.resolve", ""); got != 2 {
		t.Fatalf("downstream failure wrote audit row: task.resolve = %d, want 2", got)
	}

	// Malformed downstream failure → 502 UPSTREAM_ERROR.
	e.internal.setResponder(errorResponder(http.StatusInternalServerError, "oops"))
	e.expectError("POST", "/api/admin/tasks/"+taskID+"/resolve", token, map[string]any{"action": "refund"}, http.StatusBadGateway, "UPSTREAM_ERROR")
	if got := e.auditCount("task.resolve", ""); got != 2 {
		t.Fatalf("malformed downstream failure wrote audit row")
	}
}

func TestIntegrationUpstreamUnavailable(t *testing.T) {
	e := newTestEnv(t)
	adminID, token := e.adminUser()
	targetID := e.createUser("target@example.com", "Target User", "user", "active", true)

	// Take the fake user-api down.
	e.internal.server.Close()

	// Credits: connection failure → 502 UPSTREAM_UNAVAILABLE, no audit.
	e.expectError("POST", "/api/admin/users/"+targetID+"/credits", token, map[string]any{
		"amount_micros": 1000, "kind": "grant", "note": "n", "idempotency_key": "idem-unreach",
	}, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE")
	if got := e.auditCount("user.credits", ""); got != 0 {
		t.Fatalf("unreachable credits wrote audit rows: %d", got)
	}

	// Status: same behavior.
	e.expectError("PATCH", "/api/admin/users/"+targetID+"/status", token, map[string]any{"status": "disabled"}, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE")
	if got := e.auditCount("user.status", ""); got != 0 {
		t.Fatalf("unreachable status wrote audit rows: %d", got)
	}

	// Local admin flows still work while user-api is down.
	var me UserDTO
	e.doOK("GET", "/api/admin/me", token, nil, http.StatusOK, &me)
	if me.ID != adminID {
		t.Fatalf("me while upstream down = %+v", me)
	}
}
