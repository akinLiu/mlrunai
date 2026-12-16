package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type rawSettingItem struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt string          `json:"updated_at"`
}

type rawSettingsResponse struct {
	Items []rawSettingItem `json:"items"`
}

var seededSettingKeys = []string{
	"announcement",
	"asset_retention_days",
	"default_storage_quota_mb",
	"max_concurrent_tasks_per_api_key",
	"max_concurrent_tasks_per_user",
	"max_upload_mb",
	"platform_name",
	"registration_enabled",
}

func (e *testEnv) rawSettings(token string) rawSettingsResponse {
	e.t.Helper()
	status, raw := e.do("GET", "/api/admin/settings", token, nil)
	if status != http.StatusOK {
		e.t.Fatalf("GET settings status = %d (body=%s)", status, raw)
	}
	var out rawSettingsResponse
	if err := json.Unmarshal(envelopeData(e.t, raw), &out); err != nil {
		e.t.Fatalf("decode settings: %v", err)
	}
	return out
}

func settingsValueMap(t *testing.T, resp rawSettingsResponse) map[string]string {
	t.Helper()
	out := make(map[string]string, len(resp.Items))
	for _, it := range resp.Items {
		if it.UpdatedAt == "" {
			t.Fatalf("setting %s has no updated_at", it.Key)
		}
		out[it.Key] = strings.TrimSpace(string(it.Value))
	}
	return out
}

func assertSettingsOrder(t *testing.T, resp rawSettingsResponse) {
	t.Helper()
	if len(resp.Items) != len(seededSettingKeys) {
		t.Fatalf("settings count = %d, want %d", len(resp.Items), len(seededSettingKeys))
	}
	for i, want := range seededSettingKeys {
		if resp.Items[i].Key != want {
			t.Fatalf("settings[%d].key = %q, want %q (order must be key ASC)", i, resp.Items[i].Key, want)
		}
	}
}

func TestIntegrationSettings(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.adminUser()

	// ---- GET seeded settings -------------------------------------------------
	initial := e.rawSettings(token)
	assertSettingsOrder(t, initial)
	wantInitial := map[string]string{
		"announcement":                     `""`,
		"asset_retention_days":             "15",
		"default_storage_quota_mb":         "10240",
		"max_concurrent_tasks_per_api_key": "2",
		"max_concurrent_tasks_per_user":    "4",
		"max_upload_mb":                    "50",
		"platform_name":                    `"MLRun AI"`,
		"registration_enabled":             "true",
	}
	got := settingsValueMap(t, initial)
	for k, want := range wantInitial {
		if got[k] != want {
			t.Fatalf("seeded %s = %s, want %s", k, got[k], want)
		}
	}

	// ---- PATCH all settings --------------------------------------------------
	status, raw := e.do("PATCH", "/api/admin/settings", token, map[string]any{
		"registration_enabled":             false,
		"max_upload_mb":                    200,
		"default_storage_quota_mb":         20480,
		"max_concurrent_tasks_per_user":    10,
		"max_concurrent_tasks_per_api_key": 5,
		"asset_retention_days":             30,
		"platform_name":                    "MLRun AI Pro",
		"announcement":                     "Maintenance at 02:00 UTC",
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH settings status = %d (body=%s)", status, raw)
	}
	var patched rawSettingsResponse
	if err := json.Unmarshal(envelopeData(t, raw), &patched); err != nil {
		t.Fatalf("decode PATCH settings response: %v", err)
	}
	assertSettingsOrder(t, patched)
	wantPatched := map[string]string{
		"announcement":                     `"Maintenance at 02:00 UTC"`,
		"asset_retention_days":             "30",
		"default_storage_quota_mb":         "20480",
		"max_concurrent_tasks_per_api_key": "5",
		"max_concurrent_tasks_per_user":    "10",
		"max_upload_mb":                    "200",
		"platform_name":                    `"MLRun AI Pro"`,
		"registration_enabled":             "false",
	}
	got = settingsValueMap(t, patched)
	for k, want := range wantPatched {
		if got[k] != want {
			t.Fatalf("patched %s = %s, want %s", k, got[k], want)
		}
	}
	if n := e.countRows("settings", ""); n != 8 {
		t.Fatalf("settings rows = %d, want 8 (no duplicates)", n)
	}
	if got := e.auditCount("settings.update", ""); got != 1 {
		t.Fatalf("settings.update audit rows = %d, want 1", got)
	}
	audit := e.latestAudit("settings.update")
	if audit.TargetType != "settings" || audit.ActorEmail != "admin@test.local" {
		t.Fatalf("settings.update audit = %+v", audit)
	}
	meta := mustDecodeMap(t, audit.Metadata)
	keys, ok := meta["keys"].([]any)
	if !ok || len(keys) != 8 {
		t.Fatalf("settings.update metadata keys = %v", meta["keys"])
	}
	for i, want := range seededSettingKeys {
		if keys[i] != want {
			t.Fatalf("audit keys[%d] = %v, want %s", i, keys[i], want)
		}
	}

	// ---- Partial PATCH preserves other settings -------------------------------
	e.doOK("PATCH", "/api/admin/settings", token, map[string]any{"platform_name": "MLRun AI Again"}, http.StatusOK, &patched)
	got = settingsValueMap(t, patched)
	if got["platform_name"] != `"MLRun AI Again"` || got["max_upload_mb"] != "200" || got["registration_enabled"] != "false" {
		t.Fatalf("partial PATCH settings = %+v", got)
	}
	if n := e.auditCount("settings.update", ""); n != 2 {
		t.Fatalf("settings.update audit rows = %d, want 2", n)
	}

	// Integral numbers written with a fractional part are accepted.
	e.doOK("PATCH", "/api/admin/settings", token, map[string]any{"max_upload_mb": 100.0}, http.StatusOK, &patched)
	if got = settingsValueMap(t, patched); got["max_upload_mb"] != "100" {
		t.Fatalf("integral float max_upload_mb = %s, want 100", got["max_upload_mb"])
	}
	if n := e.auditCount("settings.update", ""); n != 3 {
		t.Fatalf("settings.update audit rows = %d, want 3", n)
	}

	// Empty object returns the current list without writing audit.
	e.doOK("PATCH", "/api/admin/settings", token, map[string]any{}, http.StatusOK, &patched)
	assertSettingsOrder(t, patched)
	if n := e.auditCount("settings.update", ""); n != 3 {
		t.Fatalf("empty PATCH wrote audit row: settings.update = %d, want 3", n)
	}

	// ---- Unknown keys → 400 UNKNOWN_SETTING, no partial write ------------------
	e.expectError("PATCH", "/api/admin/settings", token, map[string]any{"unknown_key": 1}, http.StatusBadRequest, "UNKNOWN_SETTING")
	e.expectError("PATCH", "/api/admin/settings", token, map[string]any{
		"platform_name": "Should Not Apply",
		"bogus":         true,
	}, http.StatusBadRequest, "UNKNOWN_SETTING")
	if got = settingsValueMap(t, e.rawSettings(token)); got["platform_name"] != `"MLRun AI Again"` {
		t.Fatalf("unknown key PATCH partially applied: platform_name = %s", got["platform_name"])
	}
	if n := e.auditCount("settings.update", ""); n != 3 {
		t.Fatalf("failed unknown-key PATCH wrote audit: %d", n)
	}

	// ---- Invalid values → 400 VALIDATION_ERROR, no writes ----------------------
	before := settingsValueMap(t, e.rawSettings(token))
	invalid := []struct {
		name string
		body any
	}{
		{"bool as string", map[string]any{"registration_enabled": "true"}},
		{"bool as number", map[string]any{"registration_enabled": 1}},
		{"bool as null", map[string]any{"registration_enabled": nil}},
		{"upload zero", map[string]any{"max_upload_mb": 0}},
		{"upload too large", map[string]any{"max_upload_mb": 2049}},
		{"upload fractional", map[string]any{"max_upload_mb": 10.5}},
		{"upload string", map[string]any{"max_upload_mb": "50"}},
		{"upload null", map[string]any{"max_upload_mb": nil}},
		{"upload bool", map[string]any{"max_upload_mb": true}},
		{"upload exponent fraction", map[string]any{"max_upload_mb": 1e-1}},
		{"quota zero", map[string]any{"default_storage_quota_mb": 0}},
		{"quota negative", map[string]any{"default_storage_quota_mb": -5}},
		{"quota fractional", map[string]any{"default_storage_quota_mb": 1.2}},
		{"quota string", map[string]any{"default_storage_quota_mb": "10"}},
		{"per-user zero", map[string]any{"max_concurrent_tasks_per_user": 0}},
		{"per-user too large", map[string]any{"max_concurrent_tasks_per_user": 101}},
		{"per-key zero", map[string]any{"max_concurrent_tasks_per_api_key": 0}},
		{"per-key too large", map[string]any{"max_concurrent_tasks_per_api_key": 101}},
		{"retention zero", map[string]any{"asset_retention_days": 0}},
		{"retention too large", map[string]any{"asset_retention_days": 366}},
		{"retention fractional", map[string]any{"asset_retention_days": 2.5}},
		{"platform empty", map[string]any{"platform_name": ""}},
		{"platform blank", map[string]any{"platform_name": "   "}},
		{"platform number", map[string]any{"platform_name": 123}},
		{"platform too long", map[string]any{"platform_name": strings.Repeat("a", 101)}},
		{"platform null", map[string]any{"platform_name": nil}},
		{"announcement number", map[string]any{"announcement": 123}},
		{"announcement null", map[string]any{"announcement": nil}},
		{"announcement too long", map[string]any{"announcement": strings.Repeat("a", 2001)}},
		{"mixed with invalid", map[string]any{"platform_name": "Should Not Apply", "max_upload_mb": 0}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			e.expectError("PATCH", "/api/admin/settings", token, tc.body, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
	for _, rawBody := range []string{`[]`, `"string"`, `null`, `not json`, `{"max_upload_mb":10}{"max_upload_mb":20}`, ``} {
		status, body := e.do("PATCH", "/api/admin/settings", token, rawBody)
		if status != http.StatusBadRequest {
			t.Fatalf("PATCH body %q: status = %d, want 400 (body=%s)", rawBody, status, body)
		}
		var env errorEnvelope
		if err := json.Unmarshal(body, &env); err != nil || env.Error.Code != "VALIDATION_ERROR" {
			t.Fatalf("PATCH body %q: response = %s, want VALIDATION_ERROR", rawBody, body)
		}
	}
	after := settingsValueMap(t, e.rawSettings(token))
	for k, want := range before {
		if after[k] != want {
			t.Fatalf("invalid PATCH changed %s: %s -> %s", k, want, after[k])
		}
	}
	if n := e.auditCount("settings.update", ""); n != 3 {
		t.Fatalf("failed PATCH wrote audit rows: %d", n)
	}

	// ---- Boundary values accepted ----------------------------------------------
	longAnnouncement := strings.Repeat("a", 2000)
	e.doOK("PATCH", "/api/admin/settings", token, map[string]any{
		"registration_enabled":             true,
		"max_upload_mb":                    2048,
		"default_storage_quota_mb":         1,
		"max_concurrent_tasks_per_user":    100,
		"max_concurrent_tasks_per_api_key": 100,
		"asset_retention_days":             365,
		"platform_name":                    "x",
		"announcement":                     longAnnouncement,
	}, http.StatusOK, &patched)
	got = settingsValueMap(t, patched)
	if got["max_upload_mb"] != "2048" || got["asset_retention_days"] != "365" || got["max_concurrent_tasks_per_user"] != "100" || got["max_concurrent_tasks_per_api_key"] != "100" || got["default_storage_quota_mb"] != "1" || got["platform_name"] != `"x"` || got["registration_enabled"] != "true" {
		t.Fatalf("upper-boundary settings = %+v", got)
	}
	var annValue string
	for _, it := range patched.Items {
		if it.Key == "announcement" {
			if err := json.Unmarshal(it.Value, &annValue); err != nil || annValue != longAnnouncement {
				t.Fatalf("announcement len = %d, err = %v", len(annValue), err)
			}
		}
	}

	e.doOK("PATCH", "/api/admin/settings", token, map[string]any{
		"max_upload_mb":                    1,
		"default_storage_quota_mb":         1,
		"max_concurrent_tasks_per_user":    1,
		"max_concurrent_tasks_per_api_key": 1,
		"asset_retention_days":             1,
		"platform_name":                    "y",
		"announcement":                     "",
	}, http.StatusOK, &patched)
	got = settingsValueMap(t, patched)
	if got["max_upload_mb"] != "1" || got["asset_retention_days"] != "1" || got["max_concurrent_tasks_per_user"] != "1" || got["max_concurrent_tasks_per_api_key"] != "1" || got["platform_name"] != `"y"` || got["announcement"] != `""` {
		t.Fatalf("lower-boundary settings = %+v", got)
	}
	if n := e.auditCount("settings.update", ""); n != 5 {
		t.Fatalf("settings.update audit rows = %d, want 5", n)
	}

	// Final GET matches the last PATCH.
	final := settingsValueMap(t, e.rawSettings(token))
	for k, want := range got {
		if final[k] != want {
			t.Fatalf("final GET %s = %s, want %s", k, final[k], want)
		}
	}
}
