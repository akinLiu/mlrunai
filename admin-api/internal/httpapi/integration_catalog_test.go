package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

func TestIntegrationCatalogModelsAndVersions(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.adminUser()

	// ---- Seed catalog listing shape -----------------------------------------
	status, raw := e.do("GET", "/api/admin/models", token, nil)
	if status != http.StatusOK {
		t.Fatalf("list models status = %d (body=%s)", status, raw)
	}
	for _, nullArray := range []string{`"versions":null`, `"price_rules":null`, `"bindings":null`} {
		if bytes.Contains(raw, []byte(nullArray)) {
			t.Fatalf("models response contains %s: %s", nullArray, raw)
		}
	}
	var list struct {
		Items []ModelDTO `json:"items"`
	}
	if err := json.Unmarshal(envelopeData(t, raw), &list); err != nil {
		t.Fatalf("decode models: %v", err)
	}
	if len(list.Items) < 6 {
		t.Fatalf("seeded models len = %d, want >= 6", len(list.Items))
	}
	for i := 1; i < len(list.Items); i++ {
		if list.Items[i-1].DisplayOrder > list.Items[i].DisplayOrder {
			t.Fatalf("models not sorted by display_order: %d before %d", list.Items[i-1].DisplayOrder, list.Items[i].DisplayOrder)
		}
	}
	if list.Items[0].Slug != "google-imagen" || list.Items[len(list.Items)-1].Slug != "magi-2-video" {
		t.Fatalf("unexpected seeded order: first=%s last=%s", list.Items[0].Slug, list.Items[len(list.Items)-1].Slug)
	}
	imagen := list.Items[0]
	if len(imagen.Versions) != 1 {
		t.Fatalf("google-imagen versions = %d, want 1", len(imagen.Versions))
	}
	v := imagen.Versions[0]
	if v.Version != "imagen-4" || v.Label != "Imagen 4" || v.Status != "active" || v.BasePriceMicros != 40000 {
		t.Fatalf("seeded version = %+v", v)
	}
	if len(v.PriceRules) != 1 || v.PriceRules[0].ParamKey != "count" || v.PriceRules[0].ParamValue != "2" || v.PriceRules[0].PriceMicros != 40000 {
		t.Fatalf("seeded price rules = %+v", v.PriceRules)
	}
	if v.Bindings == nil || len(v.Bindings) != 0 {
		t.Fatalf("seeded bindings = %#v, want empty non-nil", v.Bindings)
	}
	var schema []map[string]any
	if err := json.Unmarshal(v.ParamSchema, &schema); err != nil || len(schema) != 2 {
		t.Fatalf("seeded param_schema = %s (%v)", v.ParamSchema, err)
	}

	// ---- Create models --------------------------------------------------------
	var m1 ModelDTO
	e.doOK("POST", "/api/admin/models", token, map[string]any{
		"slug":          "test-image",
		"name":          "Test Image",
		"vendor":        "TestVendor",
		"modality":      "image",
		"description":   "nice model",
		"display_order": 5,
	}, http.StatusCreated, &m1)
	if m1.Status != "active" || m1.DisplayOrder != 5 || m1.Description != "nice model" {
		t.Fatalf("created model = %+v", m1)
	}
	if m1.Versions == nil || len(m1.Versions) != 0 {
		t.Fatalf("created model versions = %#v, want empty non-nil", m1.Versions)
	}

	var m2 ModelDTO
	e.doOK("POST", "/api/admin/models", token, map[string]any{
		"slug":          "test-video",
		"name":          "Test Video",
		"vendor":        "TestVendor",
		"modality":      "video",
		"display_order": 6,
		"status":        "archived",
	}, http.StatusCreated, &m2)
	if m2.Status != "archived" || m2.Modality != "video" || m2.Description != "" {
		t.Fatalf("created model 2 = %+v", m2)
	}

	// Duplicate slug → 409 CONFLICT.
	e.expectError("POST", "/api/admin/models", token, map[string]any{
		"slug": "test-image", "name": "Dup", "vendor": "V", "modality": "image",
	}, http.StatusConflict, "CONFLICT")

	// Validation failures.
	baseModel := func() map[string]any {
		return map[string]any{"slug": "valid-slug", "name": "Name", "vendor": "Vendor", "modality": "image"}
	}
	badModels := []struct {
		name   string
		mutate func(m map[string]any)
	}{
		{"missing slug", func(m map[string]any) { delete(m, "slug") }},
		{"uppercase slug", func(m map[string]any) { m["slug"] = "Bad-Slug" }},
		{"underscore slug", func(m map[string]any) { m["slug"] = "bad_slug" }},
		{"blank name", func(m map[string]any) { m["name"] = "  " }},
		{"missing vendor", func(m map[string]any) { delete(m, "vendor") }},
		{"missing modality", func(m map[string]any) { delete(m, "modality") }},
		{"bad modality", func(m map[string]any) { m["modality"] = "audio" }},
		{"bad status", func(m map[string]any) { m["status"] = "draft" }},
		{"fractional display_order", func(m map[string]any) { m["display_order"] = 1.5 }},
		{"string description", func(m map[string]any) { m["description"] = 123 }},
	}
	for _, tc := range badModels {
		body := baseModel()
		tc.mutate(body)
		t.Run(tc.name, func(t *testing.T) {
			e.expectError("POST", "/api/admin/models", token, body, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
	if got := e.auditCount("model.create", ""); got != 2 {
		t.Fatalf("model.create audit rows = %d, want 2", got)
	}

	// Ordering by display_order ASC puts the new models first.
	e.doOK("GET", "/api/admin/models", token, nil, http.StatusOK, &list)
	if list.Items[0].Slug != "test-image" || list.Items[1].Slug != "test-video" || list.Items[2].Slug != "google-imagen" {
		t.Fatalf("order after insert = %s, %s, %s", list.Items[0].Slug, list.Items[1].Slug, list.Items[2].Slug)
	}

	// ---- PATCH model -----------------------------------------------------------
	var patched ModelDTO
	e.doOK("PATCH", "/api/admin/models/"+m1.ID, token, map[string]any{
		"name":          "Test Image Renamed",
		"description":   "updated",
		"display_order": 7,
		"modality":      "video",
		"status":        "archived",
	}, http.StatusOK, &patched)
	if patched.Name != "Test Image Renamed" || patched.Description != "updated" || patched.DisplayOrder != 7 || patched.Modality != "video" || patched.Status != "archived" {
		t.Fatalf("patched model = %+v", patched)
	}
	if patched.Slug != "test-image" || patched.Vendor != "TestVendor" {
		t.Fatalf("unrelated fields changed: %+v", patched)
	}
	e.doOK("GET", "/api/admin/models", token, nil, http.StatusOK, &list)
	if list.Items[0].Slug != "test-video" || list.Items[1].Slug != "test-image" {
		t.Fatalf("order after patch = %s, %s", list.Items[0].Slug, list.Items[1].Slug)
	}
	e.expectError("PATCH", "/api/admin/models/"+m1.ID, token, map[string]any{"slug": "google-imagen"}, http.StatusConflict, "CONFLICT")
	e.expectError("PATCH", "/api/admin/models/"+m1.ID, token, map[string]any{"modality": "text"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/models/"+m1.ID, token, map[string]any{"status": "draft"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/models/"+missingUUID, token, map[string]any{"name": "Ghost"}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PATCH", "/api/admin/models/not-a-uuid", token, map[string]any{"name": "Ghost"}, http.StatusNotFound, "NOT_FOUND")
	if got := e.auditCount("model.update", m1.ID); got != 1 {
		t.Fatalf("model.update audit rows = %d, want 1", got)
	}

	// ---- Versions: create defaults ---------------------------------------------
	var v1 VersionDTO
	e.doOK("POST", "/api/admin/models/"+m1.ID+"/versions", token, map[string]any{
		"version": "v1",
		"label":   "Version One",
	}, http.StatusCreated, &v1)
	if v1.ModelID != m1.ID || v1.Version != "v1" || v1.Label != "Version One" {
		t.Fatalf("created version = %+v", v1)
	}
	if v1.Status != "draft" || v1.BasePriceMicros != 0 {
		t.Fatalf("version defaults = status %q base %d", v1.Status, v1.BasePriceMicros)
	}
	if string(bytes.TrimSpace(v1.Capabilities)) != "{}" {
		t.Fatalf("default capabilities = %s, want {}", v1.Capabilities)
	}
	if string(bytes.TrimSpace(v1.ParamSchema)) != "[]" {
		t.Fatalf("default param_schema = %s, want []", v1.ParamSchema)
	}
	if v1.PriceRules == nil || len(v1.PriceRules) != 0 || v1.Bindings == nil || len(v1.Bindings) != 0 {
		t.Fatalf("version nested defaults = rules %#v bindings %#v", v1.PriceRules, v1.Bindings)
	}

	// Duplicate (model_id, version) → 409 CONFLICT.
	e.expectError("POST", "/api/admin/models/"+m1.ID+"/versions", token, map[string]any{
		"version": "v1", "label": "Dup",
	}, http.StatusConflict, "CONFLICT")

	// Create validation errors.
	badVersions := []struct {
		name string
		body any
	}{
		{"missing version", map[string]any{"label": "L"}},
		{"blank version", map[string]any{"version": "  ", "label": "L"}},
		{"missing label", map[string]any{"version": "vx"}},
		{"blank label", map[string]any{"version": "vx", "label": "  "}},
		{"negative base price", map[string]any{"version": "vx", "label": "L", "base_price_micros": -1}},
		{"fractional base price", map[string]any{"version": "vx", "label": "L", "base_price_micros": 10.5}},
		{"bad status", map[string]any{"version": "vx", "label": "L", "status": "published"}},
		{"array capabilities", map[string]any{"version": "vx", "label": "L", "capabilities": []any{1}}},
		{"string capabilities", map[string]any{"version": "vx", "label": "L", "capabilities": "text"}},
		{"object param_schema", map[string]any{"version": "vx", "label": "L", "param_schema": map[string]any{"key": "a"}}},
	}
	for _, tc := range badVersions {
		t.Run(tc.name, func(t *testing.T) {
			e.expectError("POST", "/api/admin/models/"+m1.ID+"/versions", token, tc.body, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
	e.expectError("POST", "/api/admin/models/"+missingUUID+"/versions", token, map[string]any{"version": "v1", "label": "L"}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("POST", "/api/admin/models/not-a-uuid/versions", token, map[string]any{"version": "v1", "label": "L"}, http.StatusNotFound, "NOT_FOUND")

	// param_schema rejects malformed schemas.
	badSchemas := []struct {
		name   string
		schema any
	}{
		{"not array", map[string]any{"key": "a"}},
		{"item not object", []any{"x"}},
		{"empty key", []any{map[string]any{"key": "", "label": "L", "type": "text"}}},
		{"blank key", []any{map[string]any{"key": "  ", "label": "L", "type": "text"}}},
		{"empty label", []any{map[string]any{"key": "a", "label": "", "type": "text"}}},
		{"invalid type", []any{map[string]any{"key": "a", "label": "L", "type": "color"}}},
		{"duplicate keys", []any{
			map[string]any{"key": "a", "label": "A", "type": "text"},
			map[string]any{"key": "a", "label": "B", "type": "boolean"},
		}},
		{"select missing options", []any{map[string]any{"key": "s", "label": "S", "type": "select"}}},
		{"select empty options", []any{map[string]any{"key": "s", "label": "S", "type": "select", "options": []any{}}}},
		{"select non-string option", []any{map[string]any{"key": "s", "label": "S", "type": "select", "options": []any{1}}}},
		{"select empty-string option", []any{map[string]any{"key": "s", "label": "S", "type": "select", "options": []any{"a", " "}}}},
		{"required non-bool", []any{map[string]any{"key": "a", "label": "A", "type": "text", "required": "yes"}}},
		{"number string min", []any{map[string]any{"key": "n", "label": "N", "type": "number", "min": "1"}}},
		{"number string max", []any{map[string]any{"key": "n", "label": "N", "type": "number", "max": "10"}}},
		{"min greater than max", []any{map[string]any{"key": "n", "label": "N", "type": "number", "min": 10, "max": 5}}},
	}
	for _, tc := range badSchemas {
		t.Run("param_schema/"+tc.name, func(t *testing.T) {
			e.expectError("POST", "/api/admin/models/"+m1.ID+"/versions", token, map[string]any{
				"version": "vbad", "label": "Bad Schema", "param_schema": tc.schema,
			}, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}

	// ---- Versions: create with full valid schema --------------------------------
	goodSchema := []any{
		map[string]any{"key": "size", "label": "Size", "type": "select", "required": true, "default": "1024x1024", "options": []any{"1024x1024", "2048x2048"}},
		map[string]any{"key": "steps", "label": "Steps", "type": "number", "required": false, "default": 20, "min": 1, "max": 50},
		map[string]any{"key": "enhance", "label": "Enhance", "type": "boolean", "default": true},
		map[string]any{"key": "extra_prompt", "label": "Extra Prompt", "type": "text", "required": false, "default": ""},
	}
	var v2 VersionDTO
	e.doOK("POST", "/api/admin/models/"+m1.ID+"/versions", token, map[string]any{
		"version":           "v2",
		"label":             "Version Two",
		"capabilities":      map[string]any{"text_to_image": true, "image_to_image": true},
		"param_schema":      goodSchema,
		"base_price_micros": 100000,
		"status":            "active",
	}, http.StatusCreated, &v2)
	if v2.Status != "active" || v2.BasePriceMicros != 100000 {
		t.Fatalf("v2 = %+v", v2)
	}
	var caps map[string]any
	if err := json.Unmarshal(v2.Capabilities, &caps); err != nil || caps["text_to_image"] != true || caps["image_to_image"] != true {
		t.Fatalf("v2 capabilities = %s", v2.Capabilities)
	}
	var decodedSchema []map[string]any
	if err := json.Unmarshal(v2.ParamSchema, &decodedSchema); err != nil || len(decodedSchema) != 4 {
		t.Fatalf("v2 param_schema = %s (%v)", v2.ParamSchema, err)
	}
	if decodedSchema[0]["key"] != "size" || decodedSchema[0]["type"] != "select" || decodedSchema[1]["min"] != float64(1) || decodedSchema[1]["max"] != float64(50) || decodedSchema[2]["type"] != "boolean" || decodedSchema[3]["key"] != "extra_prompt" {
		t.Fatalf("v2 param_schema decoded = %+v", decodedSchema)
	}

	// ---- Versions: PATCH ---------------------------------------------------------
	var v1Updated VersionDTO
	e.doOK("PATCH", "/api/admin/versions/"+v1.ID, token, map[string]any{
		"label":             "Version One Updated",
		"capabilities":      map[string]any{"text_to_image": false},
		"param_schema":      []any{map[string]any{"key": "size", "label": "Size", "type": "select", "options": []any{"a", "b"}}},
		"base_price_micros": 25000,
		"status":            "active",
	}, http.StatusOK, &v1Updated)
	if v1Updated.Label != "Version One Updated" || v1Updated.BasePriceMicros != 25000 || v1Updated.Status != "active" {
		t.Fatalf("updated v1 = %+v", v1Updated)
	}
	var v1Caps map[string]any
	if err := json.Unmarshal(v1Updated.Capabilities, &v1Caps); err != nil || v1Caps["text_to_image"] != false {
		t.Fatalf("v1 capabilities = %s", v1Updated.Capabilities)
	}
	var v1Schema []map[string]any
	if err := json.Unmarshal(v1Updated.ParamSchema, &v1Schema); err != nil || len(v1Schema) != 1 || v1Schema[0]["key"] != "size" {
		t.Fatalf("v1 param_schema = %s", v1Updated.ParamSchema)
	}
	if v1Updated.Version != "v1" || v1Updated.PriceRules == nil || v1Updated.Bindings == nil {
		t.Fatalf("v1 nested/locked fields = %+v", v1Updated)
	}

	// Partial patch preserves other fields.
	e.doOK("PATCH", "/api/admin/versions/"+v1.ID, token, map[string]any{"base_price_micros": 30000}, http.StatusOK, &v1Updated)
	if v1Updated.BasePriceMicros != 30000 || v1Updated.Label != "Version One Updated" || v1Updated.Status != "active" {
		t.Fatalf("partial v1 update = %+v", v1Updated)
	}

	// PATCH validation and 404s.
	e.expectError("PATCH", "/api/admin/versions/"+v1.ID, token, map[string]any{"status": "published"}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/versions/"+v1.ID, token, map[string]any{"base_price_micros": -5}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/versions/"+v1.ID, token, map[string]any{"param_schema": map[string]any{"a": 1}}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/versions/"+v1.ID, token, map[string]any{"capabilities": []any{1}}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/versions/"+v1.ID, token, map[string]any{"label": " "}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/versions/"+missingUUID, token, map[string]any{"label": "Ghost"}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PATCH", "/api/admin/versions/not-a-uuid", token, map[string]any{"label": "Ghost"}, http.StatusNotFound, "NOT_FOUND")

	// ---- Nested catalog shape -----------------------------------------------------
	e.doOK("GET", "/api/admin/models", token, nil, http.StatusOK, &list)
	var found *ModelDTO
	for i := range list.Items {
		if list.Items[i].ID == m1.ID {
			found = &list.Items[i]
		}
	}
	if found == nil {
		t.Fatalf("created model missing from list")
	}
	if len(found.Versions) != 2 {
		t.Fatalf("model versions = %d, want 2", len(found.Versions))
	}
	if found.Versions[0].Version != "v1" || found.Versions[1].Version != "v2" {
		t.Fatalf("versions order = %s, %s (want created_at ASC)", found.Versions[0].Version, found.Versions[1].Version)
	}
	if found.Versions[0].PriceRules == nil || found.Versions[0].Bindings == nil || found.Versions[1].PriceRules == nil || found.Versions[1].Bindings == nil {
		t.Fatalf("nested price_rules/bindings must be empty arrays, not null")
	}
	var v2Schema []map[string]any
	if err := json.Unmarshal(found.Versions[1].ParamSchema, &v2Schema); err != nil || len(v2Schema) != 4 {
		t.Fatalf("v2 nested param_schema = %s", found.Versions[1].ParamSchema)
	}

	// Audits: 2 created (v1, v2), 2 updated (v1).
	if got := e.auditCount("version.create", ""); got != 2 {
		t.Fatalf("version.create audit rows = %d, want 2", got)
	}
	if got := e.auditCount("version.update", v1.ID); got != 2 {
		t.Fatalf("version.update audit rows = %d, want 2", got)
	}
	audit := e.latestAudit("version.update")
	if audit.TargetType != "model_version" || audit.TargetID != v1.ID {
		t.Fatalf("version.update audit = %+v", audit)
	}
}

func TestIntegrationPriceRules(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.adminUser()
	_, versionID := e.seededVersion("openai-gpt-image")

	const seededCount = 2
	if got := e.countRows("price_rules", "model_version_id = $1", versionID); got != seededCount {
		t.Fatalf("seeded price rules = %d, want %d", got, seededCount)
	}

	// ---- Validation failures leave existing rules untouched ---------------------
	invalid := []struct {
		name string
		body any
	}{
		{"missing rules", map[string]any{}},
		{"null rules", map[string]any{"rules": nil}},
		{"non-array rules", map[string]any{"rules": "x"}},
		{"empty key", map[string]any{"rules": []any{map[string]any{"param_key": "", "param_value": "high", "price_micros": 1}}}},
		{"blank key", map[string]any{"rules": []any{map[string]any{"param_key": "  ", "param_value": "high", "price_micros": 1}}}},
		{"empty value", map[string]any{"rules": []any{map[string]any{"param_key": "quality", "param_value": "", "price_micros": 1}}}},
		{"blank value", map[string]any{"rules": []any{map[string]any{"param_key": "quality", "param_value": " ", "price_micros": 1}}}},
		{"missing price", map[string]any{"rules": []any{map[string]any{"param_key": "quality", "param_value": "high"}}}},
		{"negative price", map[string]any{"rules": []any{map[string]any{"param_key": "quality", "param_value": "high", "price_micros": -1}}}},
		{"fractional price", map[string]any{"rules": []any{map[string]any{"param_key": "quality", "param_value": "high", "price_micros": 1.5}}}},
		{"duplicate rule", map[string]any{"rules": []any{
			map[string]any{"param_key": "quality", "param_value": "high", "price_micros": 1},
			map[string]any{"param_key": "quality", "param_value": "high", "price_micros": 2},
		}}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			e.expectError("PUT", "/api/admin/versions/"+versionID+"/price-rules", token, tc.body, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
	if got := e.countRows("price_rules", "model_version_id = $1", versionID); got != seededCount {
		t.Fatalf("invalid PUTs changed price rules: count = %d, want %d", got, seededCount)
	}
	if got := e.auditCount("version.price_rules", ""); got != 0 {
		t.Fatalf("invalid PUTs wrote audit rows: %d", got)
	}
	e.expectError("PUT", "/api/admin/versions/"+missingUUID+"/price-rules", token, map[string]any{"rules": []any{}}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PUT", "/api/admin/versions/not-a-uuid/price-rules", token, map[string]any{"rules": []any{}}, http.StatusNotFound, "NOT_FOUND")

	// ---- Replace rules atomically ------------------------------------------------
	var out VersionDTO
	e.doOK("PUT", "/api/admin/versions/"+versionID+"/price-rules", token, map[string]any{
		"rules": []any{
			map[string]any{"param_key": "quality", "param_value": "high", "price_micros": 20000},
			map[string]any{"param_key": "count", "param_value": "2", "price_micros": 40000},
			map[string]any{"param_key": "size", "param_value": "2048x2048", "price_micros": 30000},
		},
	}, http.StatusOK, &out)
	if len(out.PriceRules) != 3 {
		t.Fatalf("price rules len = %d, want 3", len(out.PriceRules))
	}
	wantOrder := []PriceRuleDTO{
		{ParamKey: "count", ParamValue: "2", PriceMicros: 40000},
		{ParamKey: "quality", ParamValue: "high", PriceMicros: 20000},
		{ParamKey: "size", ParamValue: "2048x2048", PriceMicros: 30000},
	}
	for i, want := range wantOrder {
		if out.PriceRules[i] != want {
			t.Fatalf("price_rules[%d] = %+v, want %+v", i, out.PriceRules[i], want)
		}
	}
	if got := e.countRows("price_rules", "model_version_id = $1", versionID); got != 3 {
		t.Fatalf("db price rules = %d, want 3", got)
	}

	// Second PUT replaces everything (old rows removed).
	e.doOK("PUT", "/api/admin/versions/"+versionID+"/price-rules", token, map[string]any{
		"rules": []any{
			map[string]any{"param_key": "quality", "param_value": "high", "price_micros": 35000},
		},
	}, http.StatusOK, &out)
	if len(out.PriceRules) != 1 || out.PriceRules[0].PriceMicros != 35000 || out.PriceRules[0].ParamKey != "quality" {
		t.Fatalf("replaced price rules = %+v", out.PriceRules)
	}
	if got := e.countRows("price_rules", "model_version_id = $1", versionID); got != 1 {
		t.Fatalf("db price rules after replace = %d, want 1", got)
	}

	// Empty list clears rules; zero price is allowed.
	e.doOK("PUT", "/api/admin/versions/"+versionID+"/price-rules", token, map[string]any{"rules": []any{}}, http.StatusOK, &out)
	if out.PriceRules == nil || len(out.PriceRules) != 0 {
		t.Fatalf("cleared price rules = %#v, want empty non-nil", out.PriceRules)
	}
	e.doOK("PUT", "/api/admin/versions/"+versionID+"/price-rules", token, map[string]any{
		"rules": []any{map[string]any{"param_key": "size", "param_value": "1024x1024", "price_micros": 0}},
	}, http.StatusOK, &out)
	if len(out.PriceRules) != 1 || out.PriceRules[0].PriceMicros != 0 {
		t.Fatalf("zero price rule = %+v", out.PriceRules)
	}

	// Nested catalog exposes the updated rules.
	var list struct {
		Items []ModelDTO `json:"items"`
	}
	e.doOK("GET", "/api/admin/models", token, nil, http.StatusOK, &list)
	var nested *VersionDTO
	for i := range list.Items {
		if list.Items[i].Slug != "openai-gpt-image" {
			continue
		}
		for j := range list.Items[i].Versions {
			if list.Items[i].Versions[j].ID == versionID {
				nested = &list.Items[i].Versions[j]
			}
		}
	}
	if nested == nil || len(nested.PriceRules) != 1 || nested.PriceRules[0].ParamKey != "size" || nested.PriceRules[0].PriceMicros != 0 {
		t.Fatalf("nested price rules = %+v", nested)
	}

	if got := e.auditCount("version.price_rules", versionID); got != 4 {
		t.Fatalf("version.price_rules audit rows = %d, want 4", got)
	}
	audit := e.latestAudit("version.price_rules")
	if audit.TargetType != "model_version" || audit.TargetID != versionID {
		t.Fatalf("version.price_rules audit = %+v", audit)
	}
	meta := mustDecodeMap(t, audit.Metadata)
	if meta["rules_count"] != float64(1) {
		t.Fatalf("audit rules_count = %v, want 1", meta["rules_count"])
	}
}

func TestIntegrationBindings(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.adminUser()
	sup := e.createSupplierAPI(token, "bind-sup", "magi2")
	ch := e.createChannelAPI(token, sup.ID, "bind-chan")
	_, versionID := e.seededVersion("magi-2-video")

	// ---- Create ---------------------------------------------------------------
	var b1 BindingDTO
	e.doOK("POST", "/api/admin/versions/"+versionID+"/bindings", token, map[string]any{
		"channel_id":        ch.ID,
		"upstream_model_id": "magi-2-upstream",
	}, http.StatusCreated, &b1)
	if b1.ModelVersionID != versionID || b1.ChannelID != ch.ID || b1.UpstreamModelID != "magi-2-upstream" {
		t.Fatalf("created binding = %+v", b1)
	}
	if b1.ChannelName != "bind-chan" || b1.SupplierID != sup.ID || b1.SupplierName != "Supplier bind-sup" || b1.SupplierProtocol != "magi2" {
		t.Fatalf("binding resolved fields = %+v", b1)
	}
	if b1.Weight != 100 || b1.Priority != 0 || !b1.Enabled || !b1.ChannelEnabled || b1.SupplierStatus != "active" {
		t.Fatalf("binding defaults = %+v", b1)
	}
	if b1.CreatedAt.IsZero() {
		t.Fatalf("binding created_at is zero")
	}

	// Duplicate (version, channel, upstream) → 409 CONFLICT.
	e.expectError("POST", "/api/admin/versions/"+versionID+"/bindings", token, map[string]any{
		"channel_id": ch.ID, "upstream_model_id": "magi-2-upstream",
	}, http.StatusConflict, "CONFLICT")

	// Second binding on the same channel with a different upstream model.
	var b2 BindingDTO
	e.doOK("POST", "/api/admin/versions/"+versionID+"/bindings", token, map[string]any{
		"channel_id":        ch.ID,
		"upstream_model_id": "magi-2-upstream-b",
		"weight":            70,
		"priority":          5,
		"enabled":           false,
	}, http.StatusCreated, &b2)
	if b2.Weight != 70 || b2.Priority != 5 || b2.Enabled {
		t.Fatalf("b2 = %+v", b2)
	}

	// Validation failures.
	bad := []struct {
		name string
		body any
	}{
		{"missing channel_id", map[string]any{"upstream_model_id": "x"}},
		{"invalid channel_id", map[string]any{"channel_id": "nope", "upstream_model_id": "x"}},
		{"unknown channel_id", map[string]any{"channel_id": missingUUID, "upstream_model_id": "x"}},
		{"missing upstream", map[string]any{"channel_id": ch.ID}},
		{"blank upstream", map[string]any{"channel_id": ch.ID, "upstream_model_id": "   "}},
		{"fractional priority", map[string]any{"channel_id": ch.ID, "upstream_model_id": "x", "priority": 1.5}},
		{"wrong type enabled", map[string]any{"channel_id": ch.ID, "upstream_model_id": "x", "enabled": "no"}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			e.expectError("POST", "/api/admin/versions/"+versionID+"/bindings", token, tc.body, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
	e.expectError("POST", "/api/admin/versions/"+missingUUID+"/bindings", token, map[string]any{
		"channel_id": ch.ID, "upstream_model_id": "x",
	}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("POST", "/api/admin/versions/not-a-uuid/bindings", token, map[string]any{
		"channel_id": ch.ID, "upstream_model_id": "x",
	}, http.StatusNotFound, "NOT_FOUND")

	// ---- PATCH ------------------------------------------------------------------
	var patched BindingDTO
	e.doOK("PATCH", "/api/admin/bindings/"+b1.ID, token, map[string]any{
		"upstream_model_id": "magi-2-upstream-v2",
		"weight":            30,
		"priority":          3,
		"enabled":           false,
	}, http.StatusOK, &patched)
	if patched.UpstreamModelID != "magi-2-upstream-v2" || patched.Priority != 3 || patched.Enabled {
		t.Fatalf("patched binding = %+v", patched)
	}
	if patched.ChannelName != "bind-chan" || patched.SupplierName != "Supplier bind-sup" {
		t.Fatalf("patched binding resolved fields = %+v", patched)
	}
	for _, invalid := range []any{0, -1, 10001, 1.5} {
		e.expectError("PATCH", "/api/admin/bindings/"+b1.ID, token, map[string]any{"weight": invalid}, http.StatusBadRequest, "VALIDATION_ERROR")
		e.expectError("POST", "/api/admin/versions/"+versionID+"/bindings", token, map[string]any{"channel_id": ch.ID, "upstream_model_id": "invalid", "weight": invalid}, http.StatusBadRequest, "VALIDATION_ERROR")
	}
	// PATCH into a duplicate (channel + upstream of b2) → 409 CONFLICT.
	e.expectError("PATCH", "/api/admin/bindings/"+b1.ID, token, map[string]any{"upstream_model_id": "magi-2-upstream-b"}, http.StatusConflict, "CONFLICT")
	e.expectError("PATCH", "/api/admin/bindings/"+b1.ID, token, map[string]any{"upstream_model_id": "  "}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/bindings/"+b1.ID, token, map[string]any{"priority": 1.5}, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("PATCH", "/api/admin/bindings/"+missingUUID, token, map[string]any{"priority": 1}, http.StatusNotFound, "NOT_FOUND")
	e.expectError("PATCH", "/api/admin/bindings/not-a-uuid", token, map[string]any{"priority": 1}, http.StatusNotFound, "NOT_FOUND")

	// ---- Nested reflection of channel/supplier state ----------------------------
	e.doOK("PATCH", "/api/admin/channels/"+ch.ID, token, map[string]any{"enabled": false}, http.StatusOK, nil)
	e.doOK("PATCH", "/api/admin/suppliers/"+sup.ID, token, map[string]any{"status": "disabled"}, http.StatusOK, nil)

	var list struct {
		Items []ModelDTO `json:"items"`
	}
	e.doOK("GET", "/api/admin/models", token, nil, http.StatusOK, &list)
	var nested *VersionDTO
	for i := range list.Items {
		if list.Items[i].Slug != "magi-2-video" {
			continue
		}
		for j := range list.Items[i].Versions {
			if list.Items[i].Versions[j].ID == versionID {
				nested = &list.Items[i].Versions[j]
			}
		}
	}
	if nested == nil {
		t.Fatalf("magi-2 version missing from models list")
	}
	if len(nested.Bindings) != 2 {
		t.Fatalf("version bindings len = %d, want 2", len(nested.Bindings))
	}
	var nestedB1, nestedB2 *BindingDTO
	for i := range nested.Bindings {
		switch nested.Bindings[i].ID {
		case b1.ID:
			nestedB1 = &nested.Bindings[i]
		case b2.ID:
			nestedB2 = &nested.Bindings[i]
		}
	}
	if nestedB1 == nil || nestedB2 == nil {
		t.Fatalf("bindings missing from nested version")
	}
	if nestedB1.Weight != 30 || nestedB1.ChannelPriority != ch.Priority || nestedB1.ChannelEnabled || nestedB1.SupplierStatus != "disabled" || nestedB1.Priority != 3 || nestedB1.Enabled || nestedB1.UpstreamModelID != "magi-2-upstream-v2" {
		t.Fatalf("nested binding 1 = %+v", nestedB1)
	}
	if nestedB1.ChannelName != "bind-chan" || nestedB1.SupplierName != "Supplier bind-sup" || nestedB1.SupplierProtocol != "magi2" || nestedB1.ChannelID != ch.ID || nestedB1.SupplierID != sup.ID {
		t.Fatalf("nested binding 1 resolved = %+v", nestedB1)
	}
	if nestedB2.ChannelEnabled || nestedB2.SupplierStatus != "disabled" || nestedB2.Priority != 5 || nestedB2.Enabled || nestedB2.UpstreamModelID != "magi-2-upstream-b" {
		t.Fatalf("nested binding 2 = %+v", nestedB2)
	}

	// ---- Delete ----------------------------------------------------------------
	var del struct {
		Deleted bool `json:"deleted"`
	}
	e.doOK("DELETE", "/api/admin/bindings/"+b1.ID, token, nil, http.StatusOK, &del)
	if !del.Deleted {
		t.Fatalf("binding delete response = %+v", del)
	}
	if n := e.countRows("model_bindings", "id = $1", b1.ID); n != 0 {
		t.Fatalf("binding still present after delete")
	}
	e.expectError("DELETE", "/api/admin/bindings/"+b1.ID, token, nil, http.StatusNotFound, "NOT_FOUND")
	e.expectError("DELETE", "/api/admin/bindings/not-a-uuid", token, nil, http.StatusNotFound, "NOT_FOUND")

	e.doOK("GET", "/api/admin/models", token, nil, http.StatusOK, &list)
	for i := range list.Items {
		if list.Items[i].Slug != "magi-2-video" {
			continue
		}
		if got := len(list.Items[i].Versions[0].Bindings); got != 1 {
			t.Fatalf("bindings after delete = %d, want 1", got)
		}
	}

	// ---- Audit rows --------------------------------------------------------------
	if got := e.auditCount("binding.create", ""); got != 2 {
		t.Fatalf("binding.create audit rows = %d, want 2", got)
	}
	if got := e.auditCount("binding.update", b1.ID); got != 1 {
		t.Fatalf("binding.update audit rows = %d, want 1", got)
	}
	if got := e.auditCount("binding.delete", b1.ID); got != 1 {
		t.Fatalf("binding.delete audit rows = %d, want 1", got)
	}
	delAudit := e.latestAudit("binding.delete")
	if delAudit.TargetType != "binding" || delAudit.TargetID != b1.ID || delAudit.ActorEmail != "admin@test.local" {
		t.Fatalf("binding.delete audit = %+v", delAudit)
	}
}
