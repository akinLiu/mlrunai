package httpapi

import (
	"net/http"
	"testing"
)

func TestIntegrationChannelsCRUD(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.adminUser()

	supA := e.createSupplierAPI(token, "sup-a", "openai_images")
	supB := e.createSupplierAPI(token, "sup-b", "google_gemini")

	// ---- Validation ---------------------------------------------------------
	invalid := []struct {
		name string
		body any
	}{
		{"missing supplier_id", map[string]any{"name": "c"}},
		{"invalid supplier_id", map[string]any{"supplier_id": "nope", "name": "c"}},
		{"unknown supplier_id", map[string]any{"supplier_id": missingUUID, "name": "c"}},
		{"missing name", map[string]any{"supplier_id": supA.ID}},
		{"blank name", map[string]any{"supplier_id": supA.ID, "name": "   "}},
		{"zero timeout", map[string]any{"supplier_id": supA.ID, "name": "c", "timeout_seconds": 0}},
		{"negative timeout", map[string]any{"supplier_id": supA.ID, "name": "c", "timeout_seconds": -5}},
		{"zero concurrency", map[string]any{"supplier_id": supA.ID, "name": "c", "max_concurrency": 0}},
		{"negative concurrency", map[string]any{"supplier_id": supA.ID, "name": "c", "max_concurrency": -1}},
		{"wrong type enabled", map[string]any{"supplier_id": supA.ID, "name": "c", "enabled": "yes"}},
		{"wrong type priority", map[string]any{"supplier_id": supA.ID, "name": "c", "priority": 1.5}},
		{"string name", map[string]any{"supplier_id": supA.ID, "name": 12}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			e.expectError("POST", "/api/admin/channels", token, tc.body, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
	if got := e.auditCount("channel.create", ""); got != 0 {
		t.Fatalf("failed creates wrote audit rows: %d", got)
	}

	// ---- Create with defaults ------------------------------------------------
	var chMain ChannelDTO
	e.doOK("POST", "/api/admin/channels", token, map[string]any{
		"supplier_id": supA.ID,
		"name":        "main",
	}, http.StatusCreated, &chMain)
	if chMain.Priority != 0 || chMain.TimeoutSeconds != 120 || chMain.MaxConcurrency != 8 || !chMain.Enabled {
		t.Fatalf("channel defaults = %+v", chMain)
	}
	if chMain.SupplierID != supA.ID || chMain.SupplierName != "Supplier sup-a" || chMain.SupplierProtocol != "openai_images" {
		t.Fatalf("channel supplier fields = %+v", chMain)
	}
	if chMain.BindingsCount != 0 {
		t.Fatalf("bindings_count = %d, want 0", chMain.BindingsCount)
	}

	// ---- Create with explicit values ----------------------------------------
	var chExplicit ChannelDTO
	e.doOK("POST", "/api/admin/channels", token, map[string]any{
		"supplier_id":     supA.ID,
		"name":            "backup",
		"priority":        5,
		"timeout_seconds": 30,
		"max_concurrency": 4,
		"enabled":         false,
	}, http.StatusCreated, &chExplicit)
	if chExplicit.Priority != 5 || chExplicit.TimeoutSeconds != 30 || chExplicit.MaxConcurrency != 4 || chExplicit.Enabled {
		t.Fatalf("explicit channel = %+v", chExplicit)
	}
	if chExplicit.SupplierName != "Supplier sup-a" || chExplicit.SupplierProtocol != "openai_images" {
		t.Fatalf("explicit channel supplier = %+v", chExplicit)
	}

	// Same name under a different supplier is allowed.
	var chOther ChannelDTO
	e.doOK("POST", "/api/admin/channels", token, map[string]any{
		"supplier_id": supB.ID,
		"name":        "main",
	}, http.StatusCreated, &chOther)
	if chOther.SupplierName != "Supplier sup-b" || chOther.SupplierProtocol != "google_gemini" {
		t.Fatalf("other supplier channel = %+v", chOther)
	}

	// Duplicate (supplier_id, name) → 409 CONFLICT.
	e.expectError("POST", "/api/admin/channels", token, map[string]any{
		"supplier_id": supA.ID, "name": "main",
	}, http.StatusConflict, "CONFLICT")

	// ---- List + supplier filter ---------------------------------------------
	var list struct {
		Items []ChannelDTO `json:"items"`
	}
	e.doOK("GET", "/api/admin/channels", token, nil, http.StatusOK, &list)
	if len(list.Items) != 3 {
		t.Fatalf("channels list len = %d, want 3", len(list.Items))
	}
	e.doOK("GET", "/api/admin/channels?supplier_id="+supA.ID, token, nil, http.StatusOK, &list)
	if len(list.Items) != 2 {
		t.Fatalf("channels by supplier A len = %d, want 2", len(list.Items))
	}
	for _, it := range list.Items {
		if it.SupplierID != supA.ID {
			t.Fatalf("filter leaked channel from supplier %s", it.SupplierID)
		}
	}
	e.doOK("GET", "/api/admin/channels?supplier_id="+missingUUID, token, nil, http.StatusOK, &list)
	if len(list.Items) != 0 || list.Items == nil {
		t.Fatalf("unknown supplier filter items = %#v, want empty non-nil", list.Items)
	}
	e.expectError("GET", "/api/admin/channels?supplier_id=bad", token, nil, http.StatusBadRequest, "VALIDATION_ERROR")

	// ---- PATCH ---------------------------------------------------------------
	var updated ChannelDTO
	e.doOK("PATCH", "/api/admin/channels/"+chExplicit.ID, token, map[string]any{
		"name":            "backup-2",
		"priority":        9,
		"timeout_seconds": 60,
		"max_concurrency": 2,
		"enabled":         true,
	}, http.StatusOK, &updated)
	if updated.Name != "backup-2" || updated.Priority != 9 || updated.TimeoutSeconds != 60 || updated.MaxConcurrency != 2 || !updated.Enabled {
		t.Fatalf("patched channel = %+v", updated)
	}
	if updated.SupplierID != supA.ID || updated.SupplierName != "Supplier sup-a" {
		t.Fatalf("patched channel supplier = %+v", updated)
	}

	// Partial PATCH only changes provided fields.
	e.doOK("PATCH", "/api/admin/channels/"+chExplicit.ID, token, map[string]any{"priority": 11}, http.StatusOK, &updated)
	if updated.Priority != 11 || updated.Name != "backup-2" || updated.TimeoutSeconds != 60 {
		t.Fatalf("partial patch channel = %+v", updated)
	}

	// PATCH to a duplicate name within the supplier → 409 CONFLICT.
	e.expectError("PATCH", "/api/admin/channels/"+chExplicit.ID, token, map[string]any{"name": "main"}, http.StatusConflict, "CONFLICT")
	// Invalid values.
	e.expectError("PATCH", "/api/admin/channels/"+chExplicit.ID, token, map[string]any{"timeout_seconds": 0}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/channels/"+chExplicit.ID, token, map[string]any{"max_concurrency": 0}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/channels/"+chExplicit.ID, token, map[string]any{"name": "  "}, http.StatusBadRequest, "VALIDATION_ERROR")
	// Unknown / malformed ids.
	e.expectError("PATCH", "/api/admin/channels/"+missingUUID, token, map[string]any{"enabled": false}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PATCH", "/api/admin/channels/not-a-uuid", token, map[string]any{"enabled": false}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("DELETE", "/api/admin/channels/"+missingUUID, token, nil, http.StatusNotFound, "NOT_FOUND")
	e.expectError("DELETE", "/api/admin/channels/not-a-uuid", token, nil, http.StatusNotFound, "NOT_FOUND")

	// ---- Delete blocked by model binding ------------------------------------
	_, versionID := e.seededVersion("google-imagen")
	var binding BindingDTO
	e.doOK("POST", "/api/admin/versions/"+versionID+"/bindings", token, map[string]any{
		"channel_id":        chMain.ID,
		"upstream_model_id": "imagen-4",
	}, http.StatusCreated, &binding)

	e.doOK("GET", "/api/admin/channels?supplier_id="+supA.ID, token, nil, http.StatusOK, &list)
	foundMain := false
	for _, it := range list.Items {
		if it.ID == chMain.ID {
			foundMain = true
			if it.BindingsCount != 1 {
				t.Fatalf("main bindings_count = %d, want 1", it.BindingsCount)
			}
		}
	}
	if !foundMain {
		t.Fatalf("main channel missing from list")
	}

	e.expectError("DELETE", "/api/admin/channels/"+chMain.ID, token, nil, http.StatusConflict, "CHANNEL_IN_USE")
	if n := e.countRows("channels", "id = $1", chMain.ID); n != 1 {
		t.Fatalf("channel deleted despite binding")
	}
	if n := e.auditCount("channel.delete", chMain.ID); n != 0 {
		t.Fatalf("blocked delete wrote audit row: %d", n)
	}

	// Removing the binding unblocks deletion.
	var delBinding struct {
		Deleted bool `json:"deleted"`
	}
	e.doOK("DELETE", "/api/admin/bindings/"+binding.ID, token, nil, http.StatusOK, &delBinding)
	if !delBinding.Deleted {
		t.Fatalf("binding delete response = %+v", delBinding)
	}

	var delChannel struct {
		Deleted bool `json:"deleted"`
	}
	e.doOK("DELETE", "/api/admin/channels/"+chMain.ID, token, nil, http.StatusOK, &delChannel)
	if !delChannel.Deleted {
		t.Fatalf("channel delete response = %+v", delChannel)
	}
	if n := e.countRows("channels", "id = $1", chMain.ID); n != 0 {
		t.Fatalf("channel still present after delete")
	}
	e.expectError("DELETE", "/api/admin/channels/"+chMain.ID, token, nil, http.StatusNotFound, "NOT_FOUND")

	// ---- Audit rows ----------------------------------------------------------
	// Successful creates: chMain, chExplicit, chOther (3); updates: 2; deletes: 1.
	if got := e.auditCount("channel.create", ""); got != 3 {
		t.Fatalf("channel.create audit rows = %d, want 3", got)
	}
	if got := e.auditCount("channel.update", chExplicit.ID); got != 2 {
		t.Fatalf("channel.update audit rows = %d, want 2", got)
	}
	if got := e.auditCount("channel.delete", chMain.ID); got != 1 {
		t.Fatalf("channel.delete audit rows = %d, want 1", got)
	}
	createAudit := e.latestAudit("channel.create")
	if createAudit.TargetType != "channel" || createAudit.ActorEmail != "admin@test.local" {
		t.Fatalf("channel.create audit = %+v", createAudit)
	}
	meta := mustDecodeMap(t, createAudit.Metadata)
	if meta["name"] == nil || meta["supplier_id"] == nil {
		t.Fatalf("channel.create metadata = %s", createAudit.Metadata)
	}
	updateAudit := e.latestAudit("channel.update")
	uMeta := mustDecodeMap(t, updateAudit.Metadata)
	if updateAudit.TargetID != chExplicit.ID || uMeta["supplier_id"] != supA.ID {
		t.Fatalf("channel.update audit = %+v meta=%s", updateAudit, updateAudit.Metadata)
	}
}
