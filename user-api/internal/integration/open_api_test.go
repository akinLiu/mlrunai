package integration

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mlrunai/user-api/internal/ratelimit"
	"mlrunai/user-api/internal/service"
)

type apiKeyCreated struct {
	APIKey service.APIKey `json:"api_key"`
	Secret string         `json:"secret"`
}

func (e *testEnv) createAPIKey(token string, body map[string]any) apiKeyCreated {
	e.t.Helper()
	var out apiKeyCreated
	e.do(http.MethodPost, "/api/web/api-keys", token, body, nil).expect(e.t, http.StatusCreated).decode(e.t, &out)
	return out
}

func (e *testEnv) createOpenTask(secret string, body map[string]any, headerKey string) apiResp {
	e.t.Helper()
	headers := map[string]string{}
	if headerKey != "" {
		headers["Idempotency-Key"] = headerKey
	}
	return e.do(http.MethodPost, "/open/v1/tasks", secret, body, headers)
}

// TestOpenAPIScenario covers scenario 7: API key creation/listing (secret shown
// once), open model filtering via allowed_model_ids, idempotency via header,
// shared wallet, revoked keys, cross-user 404s, forbidden models 403, spend
// limit 402, per-key concurrency 429 and per-key rate limiting.
func TestOpenAPIScenario(t *testing.T) {
	e := newTestEnv(t)
	token, user := e.signup("apiuser@example.com")
	e.mustGrant(user.ID, 1000000, "grant-openapi-1")

	vGPT := e.versionID("gpt-image-1")
	vImagen := e.versionID("imagen-4")
	e.bind(vGPT, "openai_images", "http://upstream.invalid", "gpt-key", nil, "gpt-open")
	e.bind(vImagen, "google_gemini", "http://gemini.invalid", "gem-key", nil, "imagen-4-up")

	// Fake upstream returning one inline PNG for T1 (worker run later).
	openaiFake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/generations" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(testPNG)+`"}]}`)
	}))
	defer openaiFake.Close()
	// Repoint the gpt-image-1 binding at the working fake upstream.
	if _, err := e.Pool.Exec(e.ctx(), `
		UPDATE suppliers SET base_url = $2
		WHERE id = (SELECT s.id FROM suppliers s JOIN channels c ON c.supplier_id = s.id
		            JOIN model_bindings b ON b.channel_id = c.id WHERE b.model_version_id = $1)`,
		vGPT, openaiFake.URL); err != nil {
		t.Fatalf("repoint supplier: %v", err)
	}

	// --- API key creation ------------------------------------------------------
	full := e.createAPIKey(token, map[string]any{"name": "full access"})
	if !strings.HasPrefix(full.Secret, "sk_live_") || len(full.Secret) != 56 {
		t.Fatalf("unexpected secret format: %q", full.Secret)
	}
	if full.APIKey.Prefix != full.Secret[:10] || full.APIKey.Status != "active" ||
		full.APIKey.AllowedModelIDs != nil || full.APIKey.SpendLimitMicros != nil ||
		full.APIKey.LastUsedAt != nil || full.APIKey.RevokedAt != nil {
		t.Fatalf("unexpected created key: %+v", full.APIKey)
	}
	var storedHash, storedPrefix, storedStatus string
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT key_hash, prefix, status FROM api_keys WHERE id = $1`, full.APIKey.ID).
		Scan(&storedHash, &storedPrefix, &storedStatus); err != nil {
		t.Fatalf("query api key: %v", err)
	}
	if storedPrefix != full.Secret[:10] || storedStatus != "active" {
		t.Fatalf("stored prefix/status mismatch: %s / %s", storedPrefix, storedStatus)
	}
	if storedHash == full.Secret || len(storedHash) != 64 || strings.Contains(storedHash, "sk_live_") {
		t.Fatalf("key_hash should be a sha256 hex digest of the secret, got %q", storedHash)
	}

	// Second creation must generate a different secret.
	second := e.createAPIKey(token, map[string]any{"name": "second"})
	if second.Secret == full.Secret {
		t.Fatalf("API key secrets must be unique")
	}

	// List never exposes secrets or hashes.
	listResp := e.do(http.MethodGet, "/api/web/api-keys", token, nil, nil).expect(t, http.StatusOK)
	var keyList struct {
		Items []service.APIKey `json:"items"`
	}
	listResp.decode(t, &keyList)
	if len(keyList.Items) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(keyList.Items))
	}
	if strings.Contains(string(listResp.Raw), full.Secret) || strings.Contains(string(listResp.Raw), storedHash) ||
		strings.Contains(string(listResp.Raw), "key_hash") {
		t.Fatalf("API key list leaks secret material: %s", listResp.Raw)
	}

	// Key creation validation.
	e.do(http.MethodPost, "/api/web/api-keys", token, map[string]any{"name": "  "}, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/api-keys", token, map[string]any{
		"name": "bad", "allowed_model_ids": []string{"not-a-uuid"},
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/api-keys", token, map[string]any{
		"name": "bad", "allowed_model_ids": []string{"00000000-0000-0000-0000-000000000000"},
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/api-keys", token, map[string]any{
		"name": "bad", "spend_limit_micros": -1,
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPost, "/api/web/api-keys", token, map[string]any{
		"name": "bad", "allowed_model_ids": "not-an-array",
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")

	restricted := e.createAPIKey(token, map[string]any{
		"name": "imagen only", "allowed_model_ids": []string{vImagen},
	})
	if len(restricted.APIKey.AllowedModelIDs) != 1 || restricted.APIKey.AllowedModelIDs[0] != vImagen {
		t.Fatalf("unexpected restricted allowed models: %+v", restricted.APIKey.AllowedModelIDs)
	}
	limited := e.createAPIKey(token, map[string]any{"name": "limited", "spend_limit_micros": 50000})
	if limited.APIKey.SpendLimitMicros == nil || *limited.APIKey.SpendLimitMicros != 50000 {
		t.Fatalf("unexpected spend limit: %+v", limited.APIKey.SpendLimitMicros)
	}
	concurrentKey := e.createAPIKey(token, map[string]any{"name": "concurrent"})
	rateKey := e.createAPIKey(token, map[string]any{"name": "rate"})

	// --- open auth -------------------------------------------------------------
	e.do(http.MethodGet, "/open/v1/models", "", nil, nil).expectErr(t, http.StatusUnauthorized, "INVALID_API_KEY")
	e.do(http.MethodGet, "/open/v1/models", "sk_live_not_a_real_key", nil, nil).
		expectErr(t, http.StatusUnauthorized, "INVALID_API_KEY")
	e.do(http.MethodGet, "/open/v1/models", "not-a-key", nil, nil).expectErr(t, http.StatusUnauthorized, "INVALID_API_KEY")
	e.do(http.MethodGet, "/open/v1/models", token, nil, nil).expectErr(t, http.StatusUnauthorized, "INVALID_API_KEY")

	// --- open models: unrestricted vs allowed_model_ids -------------------------
	var openModels struct {
		Items []service.CatalogModel `json:"items"`
	}
	e.do(http.MethodGet, "/open/v1/models", full.Secret, nil, nil).expect(t, http.StatusOK).decode(t, &openModels)
	seenVersions := map[string]bool{}
	for _, m := range openModels.Items {
		for _, v := range m.Versions {
			seenVersions[v.Version] = true
			if v.Version == "gpt-image-1" && !v.Available {
				t.Fatalf("gpt-image-1 should be available in open catalog")
			}
			if v.Version == "dall-e-3" && v.Available {
				t.Fatalf("dall-e-3 should not be available")
			}
		}
	}
	if !seenVersions["gpt-image-1"] || !seenVersions["imagen-4"] || len(seenVersions) != 6 {
		t.Fatalf("unrestricted key should see all 6 versions, got %v", seenVersions)
	}

	e.do(http.MethodGet, "/open/v1/models", restricted.Secret, nil, nil).expect(t, http.StatusOK).decode(t, &openModels)
	if len(openModels.Items) != 1 || openModels.Items[0].Slug != "google-imagen" {
		t.Fatalf("restricted key should only see google-imagen, got %+v", openModels.Items)
	}
	if len(openModels.Items[0].Versions) != 1 || openModels.Items[0].Versions[0].ID != vImagen {
		t.Fatalf("restricted key should only see imagen-4, got %+v", openModels.Items[0].Versions)
	}
	// The restricted key must not see openai-gpt-image at all.
	if strings.Contains(mustJSON(t, openModels), "gpt-image-1") {
		t.Fatalf("restricted catalog must not include gpt-image-1")
	}

	// last_used_at is updated on use.
	var lastUsed *string
	e.do(http.MethodGet, "/api/web/api-keys", token, nil, nil).expect(t, http.StatusOK).decode(t, &keyList)
	for _, k := range keyList.Items {
		if k.ID == full.APIKey.ID {
			if k.LastUsedAt == nil {
				t.Fatalf("expected last_used_at to be set after use")
			}
		}
	}
	if err := e.Pool.QueryRow(e.ctx(), `SELECT last_used_at::text FROM api_keys WHERE id = $1`, full.APIKey.ID).Scan(&lastUsed); err != nil || lastUsed == nil {
		t.Fatalf("last_used_at not persisted: %v", err)
	}

	// --- open task creation + idempotency header -------------------------------
	expectWallet := func(avail, frozen int64, label string) {
		t.Helper()
		w := e.wallet(token)
		if w.AvailableMicros != avail || w.FrozenMicros != frozen {
			t.Fatalf("%s: expected wallet %d/%d, got %d/%d", label, avail, frozen, w.AvailableMicros, w.FrozenMicros)
		}
	}
	taskBody := map[string]any{
		"model_version_id": vGPT,
		"prompt":           "open api cat",
		"idempotency_key":  "body-key-should-lose",
	}
	firstResp := e.createOpenTask(full.Secret, taskBody, "header-key-1")
	firstResp.expect(t, http.StatusCreated)
	// Exact task JSON field set (contract).
	var rawTask map[string]json.RawMessage
	if err := json.Unmarshal(firstResp.Data, &rawTask); err != nil {
		t.Fatalf("decode raw task: %v", err)
	}
	expectedKeys := []string{
		"id", "status", "modality", "source", "project_id", "model_id", "model_version_id",
		"model_slug", "model_version", "model_name", "model_version_label", "prompt", "params",
		"input_asset_ids", "price_micros", "settled_micros", "currency", "error_code",
		"error_message", "outputs", "created_at", "started_at", "finished_at",
	}
	if len(rawTask) != len(expectedKeys) {
		t.Fatalf("task JSON has %d keys, expected %d: %s", len(rawTask), len(expectedKeys), firstResp.Data)
	}
	for _, k := range expectedKeys {
		if _, ok := rawTask[k]; !ok {
			t.Fatalf("task JSON missing key %q: %s", k, firstResp.Data)
		}
	}
	var taskT1 service.Task
	firstResp.decode(t, &taskT1)
	if taskT1.Source != "api" || taskT1.Status != "queued" || taskT1.PriceMicros != 40000 || taskT1.ModelSlug != "openai-gpt-image" {
		t.Fatalf("unexpected open task: %+v", taskT1)
	}
	if taskT1.ProjectID == nil {
		t.Fatalf("open task should default to the user's default project")
	}
	var dbSource, dbKeyID, dbIdem string
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT source, api_key_id::text, idempotency_key FROM tasks WHERE id = $1`, taskT1.ID).
		Scan(&dbSource, &dbKeyID, &dbIdem); err != nil {
		t.Fatalf("query open task row: %v", err)
	}
	if dbSource != "api" || dbKeyID != full.APIKey.ID || dbIdem != "header-key-1" {
		t.Fatalf("expected header idempotency key to override body: source=%s key=%s idem=%s", dbSource, dbKeyID, dbIdem)
	}
	expectWallet(960000, 40000, "after T1 create")

	// Same header key + same payload => same task (even with a different body key).
	var replay service.Task
	e.createOpenTask(full.Secret, map[string]any{
		"model_version_id": vGPT,
		"prompt":           "open api cat",
		"idempotency_key":  "another-body-key",
	}, "header-key-1").expect(t, http.StatusOK).decode(t, &replay)
	if replay.ID != taskT1.ID {
		t.Fatalf("open replay returned different task: %s vs %s", replay.ID, taskT1.ID)
	}
	// Same header key + different payload => 409.
	e.createOpenTask(full.Secret, map[string]any{
		"model_version_id": vGPT,
		"prompt":           "different prompt",
	}, "header-key-1").expectErr(t, http.StatusConflict, "IDEMPOTENCY_CONFLICT")
	expectWallet(960000, 40000, "after open idempotent replay")

	// Web tasks use a separate idempotency namespace (source=web).
	var webTask service.Task
	e.createTask(token, map[string]any{
		"model_version_id": vGPT,
		"prompt":           "open api cat",
		"idempotency_key":  "header-key-1",
	}).expect(t, http.StatusCreated).decode(t, &webTask)
	if webTask.ID == taskT1.ID || webTask.Source != "web" {
		t.Fatalf("web task should be independent from open task: %+v", webTask)
	}
	expectWallet(920000, 80000, "after web task with same key")
	// Web replay with the same key does NOT return the open task.
	var webReplay service.Task
	e.createTask(token, map[string]any{
		"model_version_id": vGPT,
		"prompt":           "open api cat",
		"idempotency_key":  "header-key-1",
	}).expect(t, http.StatusOK).decode(t, &webReplay)
	if webReplay.ID != webTask.ID {
		t.Fatalf("web replay returned wrong task: %+v", webReplay)
	}
	// Cancel the web task to release its freeze (via the web endpoint).
	e.cancelTask(token, webTask.ID).expect(t, http.StatusOK)
	expectWallet(960000, 40000, "after canceling web task")

	// --- forbidden model (allowed_model_ids) -----------------------------------
	e.createOpenTask(restricted.Secret, map[string]any{
		"model_version_id": vGPT,
		"prompt":           "should be forbidden",
	}, "").expectErr(t, http.StatusForbidden, "MODEL_NOT_ALLOWED")
	expectWallet(960000, 40000, "after forbidden model attempt")

	// Allowed model succeeds; open cancel refunds.
	var taskT2 service.Task
	e.createOpenTask(restricted.Secret, map[string]any{
		"model_version_id": vImagen,
		"prompt":           "imagen via open api",
	}, "").expect(t, http.StatusCreated).decode(t, &taskT2)
	if taskT2.Source != "api" || taskT2.ModelSlug != "google-imagen" || taskT2.PriceMicros != 40000 {
		t.Fatalf("unexpected restricted task: %+v", taskT2)
	}
	expectWallet(920000, 80000, "after T2 create")
	var cancelledT2 service.Task
	e.do(http.MethodPost, "/open/v1/tasks/"+taskT2.ID+"/cancel", restricted.Secret, nil, nil).
		expect(t, http.StatusOK).decode(t, &cancelledT2)
	if cancelledT2.Status != "canceled" {
		t.Fatalf("expected canceled T2: %+v", cancelledT2)
	}
	expectWallet(960000, 40000, "after T2 cancel")
	e.do(http.MethodPost, "/open/v1/tasks/"+taskT2.ID+"/cancel", restricted.Secret, nil, nil).
		expectErr(t, http.StatusConflict, "TASK_NOT_CANCELABLE")

	// --- shared wallet + cross-user isolation ----------------------------------
	var openWallet service.Wallet
	e.do(http.MethodGet, "/open/v1/wallet", full.Secret, nil, nil).expect(t, http.StatusOK).decode(t, &openWallet)
	if openWallet.AvailableMicros != 960000 || openWallet.FrozenMicros != 40000 {
		t.Fatalf("open wallet should match web wallet: %+v", openWallet)
	}
	var usage struct {
		Items []service.LedgerEntry `json:"items"`
		Total int                   `json:"total"`
	}
	e.do(http.MethodGet, "/open/v1/usage", full.Secret, nil, nil).expect(t, http.StatusOK).decode(t, &usage)
	if usage.Total < 4 || len(usage.Items) == 0 {
		t.Fatalf("unexpected usage payload: %+v", usage)
	}
	// usage is newest-first and matches the web ledger.
	if usage.Items[0].ID != e.ledger(token)[0].ID {
		t.Fatalf("open usage and web ledger should expose the same entries")
	}

	// Cross-user: bob creates his own key and cannot read alice's task.
	bobToken, _ := e.signup("bob-open@example.com")
	bobKey := e.createAPIKey(bobToken, map[string]any{"name": "bob key"})
	e.do(http.MethodGet, "/open/v1/tasks/"+taskT1.ID, bobKey.Secret, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/api/web/tasks/"+taskT1.ID, bobToken, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPost, "/open/v1/tasks/"+taskT1.ID+"/cancel", bobKey.Secret, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodGet, "/open/v1/tasks/"+taskT1.ID, full.Secret, nil, nil).expect(t, http.StatusOK)
	// Bob's open models sees no bindings available (his own catalog view).
	e.do(http.MethodGet, "/open/v1/models", bobKey.Secret, nil, nil).expect(t, http.StatusOK)

	// Open task list filters and pagination.
	var openList struct {
		Items    []service.Task `json:"items"`
		Total    int            `json:"total"`
		Page     int            `json:"page"`
		PageSize int            `json:"page_size"`
	}
	e.do(http.MethodGet, "/open/v1/tasks?status=queued&page_size=1", full.Secret, nil, nil).
		expect(t, http.StatusOK).decode(t, &openList)
	if openList.Total != 1 || len(openList.Items) != 1 || openList.Items[0].ID != taskT1.ID || openList.PageSize != 1 {
		t.Fatalf("unexpected open queued list: %+v", openList)
	}
	e.do(http.MethodGet, "/open/v1/tasks", full.Secret, nil, nil).expect(t, http.StatusOK).decode(t, &openList)
	if openList.Total != 3 { // T1, T2(canceled), webTask(canceled)
		t.Fatalf("expected 3 total tasks for alice, got %d", openList.Total)
	}
	e.do(http.MethodGet, "/open/v1/tasks?status=bogus", full.Secret, nil, nil).
		expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")

	// --- spend limit -----------------------------------------------------------
	var tl1 service.Task
	e.createOpenTask(limited.Secret, map[string]any{
		"model_version_id": vGPT, "prompt": "limited 1",
	}, "").expect(t, http.StatusCreated).decode(t, &tl1)
	expectWallet(920000, 80000, "after TL1 create")
	e.createOpenTask(limited.Secret, map[string]any{
		"model_version_id": vGPT, "prompt": "limited 2",
	}, "").expectErr(t, http.StatusPaymentRequired, "SPEND_LIMIT_EXCEEDED")
	expectWallet(920000, 80000, "after spend limit rejection")
	// Cancel TL1: in-flight spend is freed.
	e.do(http.MethodPost, "/open/v1/tasks/"+tl1.ID+"/cancel", limited.Secret, nil, nil).
		expect(t, http.StatusOK)
	expectWallet(960000, 40000, "after canceling TL1")

	// Run the worker on T1 (the only queued task): it succeeds and settles.
	fakePNG := base64.StdEncoding.EncodeToString(testPNG)
	_ = fakePNG
	e.processQueued()
	var t1Done service.Task
	e.do(http.MethodGet, "/open/v1/tasks/"+taskT1.ID, full.Secret, nil, nil).
		expect(t, http.StatusOK).decode(t, &t1Done)
	if t1Done.Status != "succeeded" || t1Done.SettledMicros != 40000 || len(t1Done.Outputs) != 1 {
		t.Fatalf("unexpected T1 after worker: %+v", t1Done)
	}
	expectWallet(960000, 0, "after T1 settle")
	if code, body, _ := e.rawGet(t1Done.Outputs[0].URL); code != http.StatusOK || string(body) != string(testPNG) {
		t.Fatalf("open task output download failed: code=%d len=%d", code, len(body))
	}
	// Open task list status=succeeded now finds T1.
	e.do(http.MethodGet, "/open/v1/tasks?status=succeeded", full.Secret, nil, nil).
		expect(t, http.StatusOK).decode(t, &openList)
	if openList.Total != 1 || openList.Items[0].ID != taskT1.ID {
		t.Fatalf("expected T1 in succeeded list: %+v", openList)
	}

	// Spend limits are tracked per API key: T1 was paid by the full key, so the
	// limited key can still spend 40000 of its 50000 limit.
	var tl1b service.Task
	e.createOpenTask(limited.Secret, map[string]any{
		"model_version_id": vGPT, "prompt": "limited after settle",
	}, "").expect(t, http.StatusCreated).decode(t, &tl1b)
	expectWallet(920000, 40000, "after TL1b create")
	e.processQueued()
	var tl1bDone service.Task
	e.do(http.MethodGet, "/open/v1/tasks/"+tl1b.ID, limited.Secret, nil, nil).
		expect(t, http.StatusOK).decode(t, &tl1bDone)
	if tl1bDone.Status != "succeeded" || tl1bDone.SettledMicros != 40000 {
		t.Fatalf("unexpected TL1b after worker: %+v", tl1bDone)
	}
	expectWallet(920000, 0, "after TL1b settle")
	// The limited key now has 40000 settled; another 40000 exceeds its 50000 limit.
	e.createOpenTask(limited.Secret, map[string]any{
		"model_version_id": vGPT, "prompt": "limited over settle",
	}, "").expectErr(t, http.StatusPaymentRequired, "SPEND_LIMIT_EXCEEDED")

	// Raise the spend limit via web PATCH: now allowed.
	var patched struct {
		APIKey service.APIKey `json:"api_key"`
	}
	e.do(http.MethodPatch, "/api/web/api-keys/"+limited.APIKey.ID, token, map[string]any{
		"name": "limited renamed", "spend_limit_micros": 100000,
	}, nil).expect(t, http.StatusOK).decode(t, &patched)
	if patched.APIKey.Name != "limited renamed" || patched.APIKey.SpendLimitMicros == nil || *patched.APIKey.SpendLimitMicros != 100000 {
		t.Fatalf("unexpected patched key: %+v", patched.APIKey)
	}
	var tl3 service.Task
	e.createOpenTask(limited.Secret, map[string]any{
		"model_version_id": vGPT, "prompt": "limited 3",
	}, "").expect(t, http.StatusCreated).decode(t, &tl3)
	expectWallet(880000, 40000, "after TL3 create")
	e.do(http.MethodPost, "/open/v1/tasks/"+tl3.ID+"/cancel", limited.Secret, nil, nil).expect(t, http.StatusOK)
	expectWallet(920000, 0, "after TL3 cancel")
	// Clearing the spend limit with explicit null.
	e.do(http.MethodPatch, "/api/web/api-keys/"+limited.APIKey.ID, token, map[string]any{
		"spend_limit_micros": nil,
	}, nil).expect(t, http.StatusOK).decode(t, &patched)
	if patched.APIKey.SpendLimitMicros != nil {
		t.Fatalf("spend limit should be cleared: %+v", patched.APIKey.SpendLimitMicros)
	}
	// Replacing allowed_model_ids and clearing it with null.
	e.do(http.MethodPatch, "/api/web/api-keys/"+limited.APIKey.ID, token, map[string]any{
		"allowed_model_ids": []string{vGPT},
	}, nil).expect(t, http.StatusOK).decode(t, &patched)
	if len(patched.APIKey.AllowedModelIDs) != 1 || patched.APIKey.AllowedModelIDs[0] != vGPT {
		t.Fatalf("allowed_model_ids patch failed: %+v", patched.APIKey.AllowedModelIDs)
	}
	e.do(http.MethodPatch, "/api/web/api-keys/"+limited.APIKey.ID, token, map[string]any{
		"allowed_model_ids": nil,
	}, nil).expect(t, http.StatusOK).decode(t, &patched)
	if patched.APIKey.AllowedModelIDs != nil {
		t.Fatalf("allowed_model_ids should be cleared to unrestricted: %+v", patched.APIKey.AllowedModelIDs)
	}
	e.do(http.MethodPatch, "/api/web/api-keys/"+limited.APIKey.ID, token, map[string]any{
		"name": "  ",
	}, nil).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.do(http.MethodPatch, "/api/web/api-keys/not-a-uuid", token, map[string]any{"name": "x"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPatch, "/api/web/api-keys/"+limited.APIKey.ID, bobToken, map[string]any{"name": "hijack"}, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- per-key concurrency (default 2) ---------------------------------------
	e.setSetting("max_concurrent_tasks_per_user", "10")
	var k1, k2 service.Task
	e.createOpenTask(concurrentKey.Secret, map[string]any{"model_version_id": vGPT, "prompt": "k1"}, "").
		expect(t, http.StatusCreated).decode(t, &k1)
	e.createOpenTask(concurrentKey.Secret, map[string]any{"model_version_id": vGPT, "prompt": "k2"}, "").
		expect(t, http.StatusCreated).decode(t, &k2)
	expectWallet(840000, 80000, "after K1/K2")
	e.createOpenTask(concurrentKey.Secret, map[string]any{"model_version_id": vGPT, "prompt": "k3"}, "").
		expectErr(t, http.StatusTooManyRequests, "CONCURRENCY_LIMIT")
	expectWallet(840000, 80000, "after key concurrency rejection")
	// The per-user limit is 10 so another key can still create tasks.
	e.do(http.MethodPost, "/open/v1/tasks/"+k1.ID+"/cancel", concurrentKey.Secret, nil, nil).expect(t, http.StatusOK)
	expectWallet(880000, 40000, "after canceling K1")
	var k3 service.Task
	e.createOpenTask(concurrentKey.Secret, map[string]any{"model_version_id": vGPT, "prompt": "k3"}, "").
		expect(t, http.StatusCreated).decode(t, &k3)
	expectWallet(840000, 80000, "after K3")

	// --- per-key rate limit (429 RATE_LIMITED) ---------------------------------
	e.API.APIKeyLimiter = ratelimit.New(3)
	for i := 0; i < 3; i++ {
		e.do(http.MethodGet, "/open/v1/wallet", rateKey.Secret, nil, nil).expect(t, http.StatusOK)
	}
	e.do(http.MethodGet, "/open/v1/wallet", rateKey.Secret, nil, nil).
		expectErr(t, http.StatusTooManyRequests, "RATE_LIMITED")
	// Rate limit is per key: another key is unaffected.
	e.do(http.MethodGet, "/open/v1/wallet", concurrentKey.Secret, nil, nil).expect(t, http.StatusOK)

	// --- open asset upload -----------------------------------------------------
	var uploaded service.Asset
	e.upload("/open/v1/assets", full.Secret, "file", "open-pic.png", testPNG, map[string]string{
		"project_id": "00000000-0000-0000-0000-000000000000",
		"folder_id":  "00000000-0000-0000-0000-000000000000",
	}).expect(t, http.StatusCreated).decode(t, &uploaded)
	if uploaded.ProjectID != nil || uploaded.FolderID != nil {
		t.Fatalf("open uploads must ignore placement fields: project=%v folder=%v", uploaded.ProjectID, uploaded.FolderID)
	}
	if uploaded.Source != "upload" || uploaded.Kind != "image" || uploaded.ContentType != "image/png" ||
		uploaded.SizeBytes != int64(len(testPNG)) {
		t.Fatalf("unexpected open asset: %+v", uploaded)
	}
	if code, body, _ := e.rawGet(uploaded.ContentURL); code != http.StatusOK || string(body) != string(testPNG) {
		t.Fatalf("open asset content_url download failed: code=%d len=%d", code, len(body))
	}
	// Visible through the web asset API as well.
	e.do(http.MethodGet, "/api/web/assets/"+uploaded.ID, token, nil, nil).expect(t, http.StatusOK)
	// Unsupported type via open upload.
	e.upload("/open/v1/assets", full.Secret, "file", "notes.txt", []byte("hello plain text"), nil).
		expectErr(t, http.StatusUnsupportedMediaType, "UNSUPPORTED_FILE_TYPE")

	// --- revoked key -----------------------------------------------------------
	var revoked struct {
		APIKey service.APIKey `json:"api_key"`
	}
	e.do(http.MethodDelete, "/api/web/api-keys/"+restricted.APIKey.ID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &revoked)
	if revoked.APIKey.Status != "revoked" || revoked.APIKey.RevokedAt == nil {
		t.Fatalf("expected revoked key: %+v", revoked.APIKey)
	}
	e.do(http.MethodGet, "/open/v1/models", restricted.Secret, nil, nil).
		expectErr(t, http.StatusUnauthorized, "INVALID_API_KEY")
	e.do(http.MethodGet, "/open/v1/wallet", restricted.Secret, nil, nil).
		expectErr(t, http.StatusUnauthorized, "INVALID_API_KEY")
	// Revoking again is idempotent; unknown ids 404.
	e.do(http.MethodDelete, "/api/web/api-keys/"+restricted.APIKey.ID, token, nil, nil).expect(t, http.StatusOK)
	e.do(http.MethodDelete, "/api/web/api-keys/00000000-0000-0000-0000-000000000000", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodDelete, "/api/web/api-keys/not-a-uuid", token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- disabled owner invalidates API key use --------------------------------
	e.do(http.MethodPost, "/internal/users/"+user.ID+"/status", "", map[string]any{"status": "disabled"},
		map[string]string{"X-Internal-Token": e.Cfg.InternalAPIToken}).expect(t, http.StatusOK)
	e.do(http.MethodGet, "/open/v1/wallet", full.Secret, nil, nil).
		expectErr(t, http.StatusUnauthorized, "INVALID_API_KEY")
	e.do(http.MethodPost, "/internal/users/"+user.ID+"/status", "", map[string]any{"status": "active"},
		map[string]string{"X-Internal-Token": e.Cfg.InternalAPIToken}).expect(t, http.StatusOK)
	e.do(http.MethodGet, "/open/v1/wallet", full.Secret, nil, nil).expect(t, http.StatusOK)

	// Final wallet matches ledger sums: 840000 available, 80000 frozen (K2, K3).
	var sumAvail, sumFrozen int64
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT COALESCE(SUM(available_delta_micros), 0), COALESCE(SUM(frozen_delta_micros), 0)
		FROM ledger_entries WHERE user_id = $1`, user.ID).Scan(&sumAvail, &sumFrozen); err != nil {
		t.Fatalf("sum ledger: %v", err)
	}
	w := e.wallet(token)
	if w.AvailableMicros != 840000 || w.FrozenMicros != 80000 {
		t.Fatalf("unexpected final wallet: %+v", w)
	}
	if sumAvail != w.AvailableMicros || sumFrozen != w.FrozenMicros {
		t.Fatalf("ledger sums (%d/%d) differ from wallet (%d/%d)", sumAvail, sumFrozen, w.AvailableMicros, w.FrozenMicros)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// TestAuthRateLimit verifies the per-IP auth rate limiter returns 429
// TOO_MANY_REQUESTS.
func TestAuthRateLimit(t *testing.T) {
	e := newTestEnv(t)
	e.API.AuthLimiter = ratelimit.New(2)
	body := map[string]any{"email": "nobody@example.com", "password": defaultPassword}
	e.do(http.MethodPost, "/api/auth/login", "", body, nil).expectErr(t, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	e.do(http.MethodPost, "/api/auth/login", "", body, nil).expectErr(t, http.StatusUnauthorized, "INVALID_CREDENTIALS")
	e.do(http.MethodPost, "/api/auth/login", "", body, nil).expectErr(t, http.StatusTooManyRequests, "TOO_MANY_REQUESTS")
	// Public endpoints are not subject to the auth limiter.
	e.do(http.MethodGet, "/api/public/config", "", nil, nil).expect(t, http.StatusOK)
	// A different auth endpoint shares the IP bucket and is still limited.
	e.do(http.MethodPost, "/api/auth/forgot-password", "", map[string]any{"email": "nobody@example.com"}, nil).
		expectErr(t, http.StatusTooManyRequests, "TOO_MANY_REQUESTS")
}
