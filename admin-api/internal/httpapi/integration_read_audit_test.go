package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestIntegrationReadLedger(t *testing.T) {
	f := newReadFixture(t)
	e := f.e

	// ---- Default list ------------------------------------------------------------
	status, raw := e.do("GET", "/api/admin/ledger", f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("list ledger status = %d (body=%s)", status, raw)
	}
	if !strings.Contains(string(raw), `"user_email":"bob@example.com"`) {
		t.Fatalf("ledger list missing joined user_email: %s", raw)
	}
	var page ledgerPage
	if err := json.Unmarshal(envelopeData(t, raw), &page); err != nil {
		t.Fatalf("decode ledger page: %v", err)
	}
	if page.Total != 3 || page.Page != 1 || page.PageSize != 20 || len(page.Items) != 3 {
		t.Fatalf("ledger page = total %d page %d size %d len %d", page.Total, page.Page, page.PageSize, len(page.Items))
	}
	if page.Items[0].ID != f.lAdjust || page.Items[1].ID != f.lSettle || page.Items[2].ID != f.lGrant {
		t.Fatalf("ledger order = %s, %s, %s", page.Items[0].ID, page.Items[1].ID, page.Items[2].ID)
	}

	adj := page.Items[0]
	if adj.UserID != f.bobID || adj.UserEmail != "bob@example.com" || adj.Type != "adjust" || adj.AvailableDeltaMicros != 250000 || adj.FrozenDeltaMicros != 0 || adj.BalanceAfterAvailable != 250000 || adj.BalanceAfterFrozen != 0 {
		t.Fatalf("adjust entry = %+v", adj)
	}
	if adj.ReferenceType != "admin" || adj.ReferenceID != "" || adj.IdempotencyKey != nil || adj.Note != "manual adjust" || adj.CreatedBy == nil || *adj.CreatedBy != f.operatorID || adj.CreatedAt.IsZero() {
		t.Fatalf("adjust entry fields = %+v", adj)
	}

	settle := page.Items[1]
	if settle.UserID != f.aliceID || settle.UserEmail != "alice@example.com" || settle.Type != "settle" || settle.AvailableDeltaMicros != -40000 || settle.BalanceAfterAvailable != 960000 {
		t.Fatalf("settle entry = %+v", settle)
	}
	if settle.ReferenceType != "task" || settle.ReferenceID != f.t1 || settle.IdempotencyKey != nil || settle.CreatedBy != nil || settle.Note != "task settle" {
		t.Fatalf("settle entry fields = %+v", settle)
	}

	grant := page.Items[2]
	if grant.UserID != f.aliceID || grant.UserEmail != "alice@example.com" || grant.Type != "grant" || grant.AvailableDeltaMicros != 1000000 || grant.BalanceAfterAvailable != 1000000 {
		t.Fatalf("grant entry = %+v", grant)
	}
	if grant.IdempotencyKey == nil || *grant.IdempotencyKey != "ledger-grant-1" || grant.CreatedBy == nil || *grant.CreatedBy != f.operatorID || grant.Note != "initial grant" || grant.ReferenceType != "admin" {
		t.Fatalf("grant entry fields = %+v", grant)
	}

	// ---- Filters -------------------------------------------------------------------
	cases := []struct {
		query     string
		wantTotal int64
		wantIDs   []string
	}{
		{"?user_id=" + f.aliceID, 2, []string{f.lSettle, f.lGrant}},
		{"?user_id=" + f.bobID, 1, []string{f.lAdjust}},
		{"?user_id=" + f.charlieID, 0, []string{}},
		{"?user_id=" + missingUUID, 0, []string{}},
		{"?type=settle", 1, []string{f.lSettle}},
		{"?type=adjust", 1, []string{f.lAdjust}},
		{"?type=grant", 1, []string{f.lGrant}},
		{"?type=freeze", 0, []string{}},
		{"?user_id=" + f.aliceID + "&type=grant", 1, []string{f.lGrant}},
		{"?user_id=" + f.aliceID + "&type=adjust", 0, []string{}},
		{"?user_id=" + f.aliceID + "&type=freeze", 0, []string{}},
	}
	for _, tc := range cases {
		t.Run("ledger"+tc.query, func(t *testing.T) {
			status, raw := e.do("GET", "/api/admin/ledger"+tc.query, f.token, nil)
			if status != http.StatusOK {
				t.Fatalf("status = %d (body=%s)", status, raw)
			}
			var p ledgerPage
			if err := json.Unmarshal(envelopeData(t, raw), &p); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if p.Total != tc.wantTotal || int64(len(p.Items)) != tc.wantTotal {
				t.Fatalf("total = %d len = %d, want %d", p.Total, len(p.Items), tc.wantTotal)
			}
			if p.Items == nil {
				t.Fatalf("items is null, want []")
			}
			got := make([]string, len(p.Items))
			for i, it := range p.Items {
				got[i] = it.ID
				if tc.query == "?user_id="+f.aliceID && it.UserEmail != "alice@example.com" {
					t.Fatalf("filtered ledger item email = %q", it.UserEmail)
				}
			}
			if !equalStrings(got, tc.wantIDs) {
				t.Fatalf("ids = %v, want %v", got, tc.wantIDs)
			}
		})
	}

	// ---- Pagination -----------------------------------------------------------------
	var p2 ledgerPage
	e.doOK("GET", "/api/admin/ledger?page=1&page_size=1", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 3 || p2.Page != 1 || p2.PageSize != 1 || len(p2.Items) != 1 || p2.Items[0].ID != f.lAdjust {
		t.Fatalf("ledger page 1 = %+v", p2)
	}
	e.doOK("GET", "/api/admin/ledger?page=2&page_size=1", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 3 || len(p2.Items) != 1 || p2.Items[0].ID != f.lSettle {
		t.Fatalf("ledger page 2 = %+v", p2)
	}
	e.doOK("GET", "/api/admin/ledger?page=4&page_size=1", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 3 || p2.Items == nil || len(p2.Items) != 0 {
		t.Fatalf("ledger page 4 = %+v", p2)
	}

	// ---- Validation/404 --------------------------------------------------------------
	e.expectError("GET", "/api/admin/ledger?user_id=xyz", f.token, nil, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("GET", "/api/admin/ledger?type=withdraw", f.token, nil, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("GET", "/api/admin/ledger?user_id=xyz&type=withdraw", f.token, nil, http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestIntegrationReadAuditLogs(t *testing.T) {
	f := newReadFixture(t)
	e := f.e

	// newReadFixture performed exactly two audited mutations: supplier.create, channel.create.
	if got := e.countRows("audit_logs", ""); got != 2 {
		t.Fatalf("fixture audit rows = %d, want 2", got)
	}

	// ---- Default list -------------------------------------------------------------
	status, raw := e.do("GET", "/api/admin/audit-logs", f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("audit logs status = %d (body=%s)", status, raw)
	}
	if strings.Contains(string(raw), "sk-readonly-secret-1234") || strings.Contains(string(raw), "api_key_encrypted") {
		t.Fatalf("audit logs leaked secret material: %s", raw)
	}
	var page auditPage
	if err := json.Unmarshal(envelopeData(t, raw), &page); err != nil {
		t.Fatalf("decode audit page: %v", err)
	}
	if page.Total != 2 || page.Page != 1 || page.PageSize != 20 || len(page.Items) != 2 {
		t.Fatalf("audit page = total %d page %d size %d len %d", page.Total, page.Page, page.PageSize, len(page.Items))
	}

	// Newest first: channel.create (written second) then supplier.create.
	chAudit := page.Items[0]
	if chAudit.Action != "channel.create" || chAudit.TargetType != "channel" || chAudit.TargetID != f.ch.ID {
		t.Fatalf("channel.create audit = %+v", chAudit)
	}
	if chAudit.ActorUserID == nil || *chAudit.ActorUserID != f.operatorID || chAudit.ActorEmail != "super@test.local" || chAudit.CreatedAt.IsZero() {
		t.Fatalf("channel.create actor = %+v", chAudit)
	}
	chMeta := mustDecodeMap(t, chAudit.Metadata)
	if chMeta["name"] != "read-chan" || chMeta["supplier_id"] != f.sup.ID || chMeta["enabled"] != true {
		t.Fatalf("channel.create metadata = %s", chAudit.Metadata)
	}
	if got := jsonInt(t, chMeta["timeout_seconds"]); got != 120 {
		t.Fatalf("channel.create timeout_seconds = %d, want 120", got)
	}
	if got := jsonInt(t, chMeta["priority"]); got != 0 {
		t.Fatalf("channel.create priority = %d, want 0", got)
	}
	if got := jsonInt(t, chMeta["max_concurrency"]); got != 8 {
		t.Fatalf("channel.create max_concurrency = %d, want 8", got)
	}

	supAudit := page.Items[1]
	if supAudit.Action != "supplier.create" || supAudit.TargetType != "supplier" || supAudit.TargetID != f.sup.ID {
		t.Fatalf("supplier.create audit = %+v", supAudit)
	}
	if supAudit.ActorUserID == nil || *supAudit.ActorUserID != f.operatorID || supAudit.ActorEmail != "super@test.local" || supAudit.CreatedAt.IsZero() {
		t.Fatalf("supplier.create actor = %+v", supAudit)
	}
	supMeta := mustDecodeMap(t, supAudit.Metadata)
	if supMeta["name"] != "Read Supplier" || supMeta["code"] != "read-sup" || supMeta["protocol"] != "openai_images" || supMeta["has_api_key"] != true || supMeta["status"] != "active" {
		t.Fatalf("supplier.create metadata = %s", supAudit.Metadata)
	}
	for _, forbiddenKey := range []string{"api_key", "api_key_encrypted", "api_key_masked"} {
		if _, exists := supMeta[forbiddenKey]; exists {
			t.Fatalf("supplier.create metadata contains %q: %s", forbiddenKey, supAudit.Metadata)
		}
	}
	if supAudit.ID >= chAudit.ID {
		t.Fatalf("audit ids not ordered newest first: channel=%d supplier=%d", chAudit.ID, supAudit.ID)
	}

	// ---- Action filter (exact match) ------------------------------------------------
	exact := []struct {
		query     string
		wantTotal int64
	}{
		{"?action=supplier.create", 1},
		{"?action=channel.create", 1},
		{"?action=supplier.update", 0},
		{"?action=supplier", 0},
		{"?action=create", 0},
		{"?action=channel", 0},
		{"?action=unknown", 0},
	}
	for _, tc := range exact {
		t.Run("audit"+tc.query, func(t *testing.T) {
			status, raw := e.do("GET", "/api/admin/audit-logs"+tc.query, f.token, nil)
			if status != http.StatusOK {
				t.Fatalf("status = %d (body=%s)", status, raw)
			}
			var p auditPage
			if err := json.Unmarshal(envelopeData(t, raw), &p); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if p.Total != tc.wantTotal || int64(len(p.Items)) != tc.wantTotal {
				t.Fatalf("total = %d len = %d, want %d", p.Total, len(p.Items), tc.wantTotal)
			}
			if p.Items == nil {
				t.Fatalf("items is null, want []")
			}
			if tc.query == "?action=supplier.create" {
				if p.Items[0].TargetID != f.sup.ID || p.Items[0].Action != "supplier.create" {
					t.Fatalf("filtered supplier.create item = %+v", p.Items[0])
				}
			}
			if tc.query == "?action=channel.create" {
				if p.Items[0].TargetID != f.ch.ID || p.Items[0].Action != "channel.create" {
					t.Fatalf("filtered channel.create item = %+v", p.Items[0])
				}
			}
		})
	}

	// ---- Pagination -------------------------------------------------------------------
	var p2 auditPage
	e.doOK("GET", "/api/admin/audit-logs?page=1&page_size=1", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 2 || p2.Page != 1 || p2.PageSize != 1 || len(p2.Items) != 1 || p2.Items[0].Action != "channel.create" {
		t.Fatalf("audit page 1 = %+v", p2)
	}
	e.doOK("GET", "/api/admin/audit-logs?page=2&page_size=1", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 2 || len(p2.Items) != 1 || p2.Items[0].Action != "supplier.create" {
		t.Fatalf("audit page 2 = %+v", p2)
	}
	e.doOK("GET", "/api/admin/audit-logs?page=3&page_size=1", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 2 || p2.Items == nil || len(p2.Items) != 0 {
		t.Fatalf("audit page 3 = %+v", p2)
	}

	// Metadata is a JSON object per row (not a stringified blob).
	var rawPage struct {
		Items []struct {
			Metadata json.RawMessage `json:"metadata"`
		} `json:"items"`
	}
	status, raw = e.do("GET", "/api/admin/audit-logs", f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("audit logs re-fetch status = %d", status)
	}
	if err := json.Unmarshal(envelopeData(t, raw), &rawPage); err != nil {
		t.Fatalf("decode raw audit page: %v", err)
	}
	if len(rawPage.Items) != 2 {
		t.Fatalf("raw audit items = %d", len(rawPage.Items))
	}
	for i, it := range rawPage.Items {
		var m map[string]any
		if err := json.Unmarshal(it.Metadata, &m); err != nil {
			t.Fatalf("audit item %d metadata is not an object: %s", i, it.Metadata)
		}
	}
}
