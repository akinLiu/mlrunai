package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"mlrunai/admin-api/internal/cryptoutil"
)

func TestIntegrationSuppliersCRUDAndSecrets(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.adminUser()

	const plaintext = "sk-live-1234567890abcdef"

	// ---- Create with API key: encrypt at rest, mask in responses -----------
	status, raw := e.do("POST", "/api/admin/suppliers", token, map[string]any{
		"name":         "Acme Images",
		"code":         "acme",
		"protocol":     "openai_images",
		"base_url":     "https://api.acme.example/v1",
		"api_key":      plaintext,
		"extra_config": map[string]any{"region": "us-east", "retries": 2},
	})
	if status != http.StatusCreated {
		t.Fatalf("create supplier status = %d, want 201 (body=%s)", status, raw)
	}
	// The raw response must never contain the plaintext or ciphertext key.
	for _, forbidden := range []string{plaintext, `"api_key":`, "api_key_encrypted"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("supplier response leaked %q: %s", forbidden, raw)
		}
	}
	var created SupplierDTO
	if err := json.Unmarshal(envelopeData(t, raw), &created); err != nil {
		t.Fatalf("decode supplier: %v", err)
	}
	if !created.HasAPIKey {
		t.Fatalf("has_api_key = false, want true")
	}
	if created.APIKeyMasked != "sk-l****cdef" {
		t.Fatalf("api_key_masked = %q, want sk-l****cdef", created.APIKeyMasked)
	}
	if created.Status != "active" {
		t.Fatalf("default status = %q, want active", created.Status)
	}
	if created.ChannelsCount != 0 {
		t.Fatalf("channels_count = %d, want 0", created.ChannelsCount)
	}
	var extra map[string]any
	if err := json.Unmarshal(created.ExtraConfig, &extra); err != nil {
		t.Fatalf("decode extra_config: %v", err)
	}
	if extra["region"] != "us-east" || extra["retries"] != float64(2) {
		t.Fatalf("extra_config = %s", created.ExtraConfig)
	}

	// DB holds AES-256-GCM ciphertext (nonce || sealed), never the plaintext.
	encrypted, masked := e.supplierKeyCiphertext(created.ID)
	if encrypted == "" || encrypted == plaintext {
		t.Fatalf("api_key_encrypted = %q, want ciphertext", encrypted)
	}
	if masked != "sk-l****cdef" {
		t.Fatalf("db api_key_masked = %q", masked)
	}
	blob, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		t.Fatalf("ciphertext is not std base64: %v", err)
	}
	if len(blob) != cryptoutil.NonceSize+len(plaintext)+16 {
		t.Fatalf("ciphertext blob len = %d, want nonce(12)+plaintext(%d)+tag(16)", len(blob), len(plaintext))
	}
	decrypted, err := cryptoutil.DecryptString(cryptoutil.DeriveKey(e.cfg.ConfigEncryptionKey), encrypted)
	if err != nil {
		t.Fatalf("decrypt stored key: %v", err)
	}
	if decrypted != plaintext {
		t.Fatalf("decrypted key = %q, want plaintext", decrypted)
	}

	// ---- Create without API key (defaults) + random nonce check ------------
	var noKey SupplierDTO
	e.doOK("POST", "/api/admin/suppliers", token, map[string]any{
		"name":     "No Key Supplier",
		"code":     "no-key",
		"protocol": "google_gemini",
		"base_url": "http://no-key.example:8080/api",
	}, http.StatusCreated, &noKey)
	if noKey.HasAPIKey || noKey.APIKeyMasked != "" {
		t.Fatalf("supplier without key: has=%v masked=%q", noKey.HasAPIKey, noKey.APIKeyMasked)
	}
	if string(noKey.ExtraConfig) != "{}" {
		t.Fatalf("default extra_config = %s, want {}", noKey.ExtraConfig)
	}
	if enc, _ := e.supplierKeyCiphertext(noKey.ID); enc != "" {
		t.Fatalf("api_key_encrypted = %q, want empty", enc)
	}

	// Same plaintext under another supplier yields a different ciphertext (random nonce).
	var sameKey SupplierDTO
	e.doOK("POST", "/api/admin/suppliers", token, map[string]any{
		"name":     "Acme Two",
		"code":     "acme-two",
		"protocol": "happywan",
		"base_url": "https://two.acme.example",
		"api_key":  plaintext,
		"status":   "disabled",
	}, http.StatusCreated, &sameKey)
	if sameKey.Status != "disabled" {
		t.Fatalf("status = %q, want disabled", sameKey.Status)
	}
	enc2, _ := e.supplierKeyCiphertext(sameKey.ID)
	if enc2 == encrypted {
		t.Fatalf("two encryptions of the same key produced identical ciphertext; nonce is not random")
	}
	if dec, err := cryptoutil.DecryptString(cryptoutil.DeriveKey(e.cfg.ConfigEncryptionKey), enc2); err != nil || dec != plaintext {
		t.Fatalf("second ciphertext decrypt = %q, err = %v", dec, err)
	}

	// ---- Duplicate code → 409 CONFLICT (no audit for failure) --------------
	e.expectError("POST", "/api/admin/suppliers", token, map[string]any{
		"name": "Dup", "code": "acme", "protocol": "magi2", "base_url": "https://dup.example",
	}, http.StatusConflict, "CONFLICT")
	if got := e.auditCount("supplier.create", ""); got != 3 {
		t.Fatalf("supplier.create audit rows = %d, want 3", got)
	}

	// ---- Validation failures ------------------------------------------------
	valid := func() map[string]any {
		return map[string]any{
			"name": "Valid", "code": "valid-code", "protocol": "magi2", "base_url": "https://valid.example/v1",
		}
	}
	invalid := []struct {
		name   string
		mutate func(m map[string]any)
	}{
		{"missing name", func(m map[string]any) { delete(m, "name") }},
		{"blank name", func(m map[string]any) { m["name"] = "   " }},
		{"missing code", func(m map[string]any) { delete(m, "code") }},
		{"uppercase code", func(m map[string]any) { m["code"] = "Valid" }},
		{"underscore code", func(m map[string]any) { m["code"] = "bad_code" }},
		{"leading dash code", func(m map[string]any) { m["code"] = "-bad" }},
		{"space code", func(m map[string]any) { m["code"] = "bad code" }},
		{"long code", func(m map[string]any) { m["code"] = strings.Repeat("a", 101) }},
		{"missing protocol", func(m map[string]any) { delete(m, "protocol") }},
		{"bad protocol", func(m map[string]any) { m["protocol"] = "anthropic" }},
		{"missing base_url", func(m map[string]any) { delete(m, "base_url") }},
		{"ftp base_url", func(m map[string]any) { m["base_url"] = "ftp://valid.example" }},
		{"hostless base_url", func(m map[string]any) { m["base_url"] = "https://" }},
		{"relative base_url", func(m map[string]any) { m["base_url"] = "valid.example/v1" }},
		{"array extra_config", func(m map[string]any) { m["extra_config"] = []any{1, 2} }},
		{"string extra_config", func(m map[string]any) { m["extra_config"] = "us" }},
		{"number extra_config", func(m map[string]any) { m["extra_config"] = 7 }},
		{"bad status", func(m map[string]any) { m["status"] = "paused" }},
		{"wrong type name", func(m map[string]any) { m["name"] = 123 }},
	}
	for _, tc := range invalid {
		body := valid()
		tc.mutate(body)
		e.expectError("POST", "/api/admin/suppliers", token, body, http.StatusBadRequest, "VALIDATION_ERROR")
	}
	if got := e.auditCount("supplier.create", ""); got != 3 {
		t.Fatalf("validation failures wrote audit rows: supplier.create = %d, want 3", got)
	}

	// ---- List ---------------------------------------------------------------
	status, raw = e.do("GET", "/api/admin/suppliers", token, nil)
	if status != http.StatusOK {
		t.Fatalf("list suppliers status = %d", status)
	}
	if strings.Contains(string(raw), plaintext) || strings.Contains(string(raw), "api_key_encrypted") || strings.Contains(string(raw), encrypted) {
		t.Fatalf("supplier list leaked key material: %s", raw)
	}
	var list struct {
		Items []SupplierDTO `json:"items"`
	}
	if err := json.Unmarshal(envelopeData(t, raw), &list); err != nil {
		t.Fatalf("decode supplier list: %v", err)
	}
	if len(list.Items) != 3 {
		t.Fatalf("supplier list len = %d, want 3", len(list.Items))
	}
	byID := map[string]SupplierDTO{}
	for _, it := range list.Items {
		byID[it.ID] = it
	}
	if byID[created.ID].APIKeyMasked != "sk-l****cdef" || !byID[created.ID].HasAPIKey {
		t.Fatalf("list masked key = %+v", byID[created.ID])
	}

	// ---- PATCH: empty/omitted api_key preserves the stored key ---------------
	oldEnc, oldMasked := e.supplierKeyCiphertext(created.ID)
	var patched SupplierDTO
	e.doOK("PATCH", "/api/admin/suppliers/"+created.ID, token, map[string]any{
		"name": "Acme Images Renamed",
	}, http.StatusOK, &patched)
	if patched.Name != "Acme Images Renamed" {
		t.Fatalf("patched name = %q", patched.Name)
	}
	if enc, masked := e.supplierKeyCiphertext(created.ID); enc != oldEnc || masked != oldMasked {
		t.Fatalf("key changed when api_key was omitted")
	}

	e.doOK("PATCH", "/api/admin/suppliers/"+created.ID, token, map[string]any{
		"api_key": "",
	}, http.StatusOK, &patched)
	if enc, masked := e.supplierKeyCiphertext(created.ID); enc != oldEnc || masked != oldMasked {
		t.Fatalf("key changed when api_key was empty")
	}
	updAudit := e.latestAudit("supplier.update")
	meta := mustDecodeMap(t, updAudit.Metadata)
	if meta["key_rotated"] != false {
		t.Fatalf("key_rotated = %v, want false", meta["key_rotated"])
	}

	// ---- PATCH: rotating the key re-encrypts and re-masks --------------------
	const rotated = "sk-live-rotated-9876543210"
	e.doOK("PATCH", "/api/admin/suppliers/"+created.ID, token, map[string]any{
		"api_key": rotated,
	}, http.StatusOK, &patched)
	if !patched.HasAPIKey || patched.APIKeyMasked != "sk-l****3210" {
		t.Fatalf("rotated supplier = has %v masked %q", patched.HasAPIKey, patched.APIKeyMasked)
	}
	newEnc, newMasked := e.supplierKeyCiphertext(created.ID)
	if newEnc == oldEnc {
		t.Fatalf("ciphertext unchanged after key rotation")
	}
	if newMasked != "sk-l****3210" {
		t.Fatalf("db masked = %q", newMasked)
	}
	if dec, err := cryptoutil.DecryptString(cryptoutil.DeriveKey(e.cfg.ConfigEncryptionKey), newEnc); err != nil || dec != rotated {
		t.Fatalf("rotated ciphertext decrypt = %q, err = %v", dec, err)
	}
	updAudit = e.latestAudit("supplier.update")
	if strings.Contains(string(updAudit.Metadata), rotated) || strings.Contains(string(updAudit.Metadata), newEnc) {
		t.Fatalf("supplier.update audit leaked key material: %s", updAudit.Metadata)
	}
	meta = mustDecodeMap(t, updAudit.Metadata)
	if meta["key_rotated"] != true {
		t.Fatalf("key_rotated = %v, want true", meta["key_rotated"])
	}
	fields, _ := meta["fields"].([]any)
	foundKeyField := false
	for _, f := range fields {
		if f == "api_key" {
			foundKeyField = true
		}
	}
	if !foundKeyField {
		t.Fatalf("audit fields = %v, want api_key", fields)
	}

	// ---- PATCH: status, extra_config, duplicate code, validation, 404 ------
	e.doOK("PATCH", "/api/admin/suppliers/"+created.ID, token, map[string]any{
		"status":       "disabled",
		"extra_config": map[string]any{"region": "eu-west"},
	}, http.StatusOK, &patched)
	if patched.Status != "disabled" {
		t.Fatalf("patched status = %q, want disabled", patched.Status)
	}
	var patchedExtra map[string]any
	if err := json.Unmarshal(patched.ExtraConfig, &patchedExtra); err != nil || patchedExtra["region"] != "eu-west" {
		t.Fatalf("patched extra_config = %s", patched.ExtraConfig)
	}
	if _, ok := patchedExtra["retries"]; ok {
		t.Fatalf("extra_config was not replaced: %s", patched.ExtraConfig)
	}
	e.expectError("PATCH", "/api/admin/suppliers/"+created.ID, token, map[string]any{"code": "no-key"}, http.StatusConflict, "CONFLICT")
	e.expectError("PATCH", "/api/admin/suppliers/"+created.ID, token, map[string]any{"status": "paused"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/suppliers/"+created.ID, token, map[string]any{"extra_config": []int{1}}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/suppliers/"+missingUUID, token, map[string]any{"name": "Ghost"}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PATCH", "/api/admin/suppliers/not-a-uuid", token, map[string]any{"name": "Ghost"}, http.StatusNotFound, "NOT_FOUND")

	// ---- DELETE blocked while channels exist --------------------------------
	ch := e.createChannelAPI(token, created.ID, "acme-main")
	status, raw = e.do("GET", "/api/admin/suppliers", token, nil)
	if status != http.StatusOK {
		t.Fatalf("list suppliers after channel: %d", status)
	}
	if err := json.Unmarshal(envelopeData(t, raw), &list); err != nil {
		t.Fatalf("decode supplier list: %v", err)
	}
	for _, it := range list.Items {
		if it.ID == created.ID && it.ChannelsCount != 1 {
			t.Fatalf("channels_count = %d, want 1", it.ChannelsCount)
		}
	}
	e.expectError("DELETE", "/api/admin/suppliers/"+created.ID, token, nil, http.StatusConflict, "SUPPLIER_IN_USE")
	if n := e.auditCount("supplier.delete", created.ID); n != 0 {
		t.Fatalf("failed delete wrote audit row: %d", n)
	}

	// Deleting the channel unblocks supplier deletion.
	var delCh struct {
		Deleted bool `json:"deleted"`
	}
	e.doOK("DELETE", "/api/admin/channels/"+ch.ID, token, nil, http.StatusOK, &delCh)
	if !delCh.Deleted {
		t.Fatalf("channel delete response = %+v", delCh)
	}

	var del struct {
		Deleted bool `json:"deleted"`
	}
	e.doOK("DELETE", "/api/admin/suppliers/"+created.ID, token, nil, http.StatusOK, &del)
	if !del.Deleted {
		t.Fatalf("supplier delete response = %+v", del)
	}
	if n := e.countRows("suppliers", "id = $1", created.ID); n != 0 {
		t.Fatalf("supplier still present after delete")
	}
	if n := e.auditCount("supplier.delete", created.ID); n != 1 {
		t.Fatalf("supplier.delete audit rows = %d, want 1", n)
	}
	delAudit := e.latestAudit("supplier.delete")
	if delAudit.TargetType != "supplier" || delAudit.TargetID != created.ID || delAudit.ActorEmail != "admin@test.local" {
		t.Fatalf("supplier.delete audit = %+v", delAudit)
	}

	// Deleting again → 404.
	e.expectError("DELETE", "/api/admin/suppliers/"+created.ID, token, nil, http.StatusNotFound, "NOT_FOUND")
	e.expectError("DELETE", "/api/admin/suppliers/not-a-uuid", token, nil, http.StatusNotFound, "NOT_FOUND")

	// Audit totals.
	if got := e.auditCount("supplier.create", ""); got != 3 {
		t.Fatalf("supplier.create = %d, want 3", got)
	}
	if got := e.auditCount("supplier.update", created.ID); got != 4 {
		t.Fatalf("supplier.update = %d, want 4", got)
	}
}

// envelopeData extracts the raw "data" member of a response envelope.
func envelopeData(t *testing.T, raw []byte) json.RawMessage {
	t.Helper()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || len(env.Data) == 0 {
		t.Fatalf("not a data envelope: %s", raw)
	}
	return env.Data
}
