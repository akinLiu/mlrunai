package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateSlug(t *testing.T) {
	valid := []string{"a", "abc", "a1-b2", "openai-gpt-image", "0", "a-"}
	for _, s := range valid {
		if _, err := validateSlug("code", s); err != nil {
			t.Errorf("validateSlug(%q) unexpected error: %v", s, err)
		}
	}
	invalid := []string{"", " ", "Abc", "-abc", "a_b", "a b", "abc!", "é", strings.Repeat("a", 101)}
	for _, s := range invalid {
		if _, err := validateSlug("code", s); err == nil {
			t.Errorf("validateSlug(%q) expected error", s)
		}
	}
}

func TestValidateProtocol(t *testing.T) {
	for _, p := range []string{"openai_images", "google_gemini", "happywan", "magi2"} {
		if _, err := validateProtocol(p); err != nil {
			t.Errorf("validateProtocol(%q) unexpected error: %v", p, err)
		}
	}
	for _, p := range []string{"", "openai", "OPENAI_IMAGES", "gemini"} {
		if _, err := validateProtocol(p); err == nil {
			t.Errorf("validateProtocol(%q) expected error", p)
		}
	}
}

func TestValidateBaseURL(t *testing.T) {
	for _, u := range []string{"http://localhost:9000", "https://api.example.com/v1", "HTTP://Example.com"} {
		if _, err := validateBaseURL(u); err != nil {
			t.Errorf("validateBaseURL(%q) unexpected error: %v", u, err)
		}
	}
	for _, u := range []string{"", "ftp://example.com", "example.com", "http://", "://bad", "javascript:alert(1)"} {
		if _, err := validateBaseURL(u); err == nil {
			t.Errorf("validateBaseURL(%q) expected error", u)
		}
	}
}

func TestValidateJSONObjectField(t *testing.T) {
	fallback := json.RawMessage(`{"default":true}`)
	got, err := validateJSONObjectField("extra_config", nil, fallback)
	if err != nil || string(got) != string(fallback) {
		t.Fatalf("absent field should use fallback, got %s, err %v", got, err)
	}
	got, err = validateJSONObjectField("extra_config", json.RawMessage("null"), fallback)
	if err != nil || string(got) != string(fallback) {
		t.Fatalf("null field should use fallback, got %s, err %v", got, err)
	}
	got, err = validateJSONObjectField("extra_config", json.RawMessage(`{"a":1}`), fallback)
	if err != nil || string(got) != `{"a":1}` {
		t.Fatalf("object field should pass through, got %s, err %v", got, err)
	}
	for _, bad := range []string{`[]`, `"str"`, `123`, `true`, `{invalid}`} {
		if _, err := validateJSONObjectField("extra_config", json.RawMessage(bad), fallback); err == nil {
			t.Errorf("extra_config %s expected error", bad)
		}
	}
}

func TestValidateParamSchemaValid(t *testing.T) {
	cases := []string{
		`[]`,
		`[{"key":"size","label":"Size","type":"select","required":true,"default":"1024x1024","options":["1024x1024","1792x1024"]}]`,
		`[{"key":"steps","label":"Steps","type":"number","required":false,"default":10,"min":1,"max":50.5}]`,
		`[{"key":"seed","label":"Seed","type":"number","required":true}]`,
		`[{"key":"enhance","label":"Enhance","type":"boolean","default":false}]`,
		`[{"key":"prompt","label":"Prompt","type":"text","required":true,"default":""}]`,
		`[{"key":"a","label":"A","type":"text"},{"key":"b","label":"B","type":"boolean"}]`,
	}
	for _, c := range cases {
		if _, err := validateParamSchema([]byte(c)); err != nil {
			t.Errorf("validateParamSchema(%s) unexpected error: %v", c, err)
		}
	}
}

func TestValidateParamSchemaInvalid(t *testing.T) {
	cases := map[string]string{
		"not array":                `{"key":"a"}`,
		"string":                   `"x"`,
		"null":                     `null`,
		"empty":                    ``,
		"item not object":          `["x"]`,
		"null item":                `[null]`,
		"missing key":              `[{"label":"L","type":"text"}]`,
		"empty key":                `[{"key":"","label":"L","type":"text"}]`,
		"blank key":                `[{"key":"   ","label":"L","type":"text"}]`,
		"non string key":           `[{"key":1,"label":"L","type":"text"}]`,
		"duplicate key":            `[{"key":"a","label":"L","type":"text"},{"key":"a","label":"L2","type":"boolean"}]`,
		"missing label":            `[{"key":"a","type":"text"}]`,
		"empty label":              `[{"key":"a","label":"","type":"text"}]`,
		"missing type":             `[{"key":"a","label":"L"}]`,
		"bad type":                 `[{"key":"a","label":"L","type":"bogus"}]`,
		"required not bool":        `[{"key":"a","label":"L","type":"text","required":"yes"}]`,
		"select no options":        `[{"key":"a","label":"L","type":"select"}]`,
		"select null opts":         `[{"key":"a","label":"L","type":"select","options":null}]`,
		"select empty opts":        `[{"key":"a","label":"L","type":"select","options":[]}]`,
		"select opts not arr":      `[{"key":"a","label":"L","type":"select","options":"x"}]`,
		"select blank option":      `[{"key":"a","label":"L","type":"select","options":["ok",""]}]`,
		"select non-string option": `[{"key":"a","label":"L","type":"select","options":["ok",1]}]`,
		"min string":               `[{"key":"a","label":"L","type":"number","min":"1"}]`,
		"max bool":                 `[{"key":"a","label":"L","type":"number","max":true}]`,
		"min gt max":               `[{"key":"a","label":"L","type":"number","min":10,"max":5}]`,
		"trailing junk":            `[] {}`,
	}
	for name, c := range cases {
		if _, err := validateParamSchema([]byte(c)); err == nil {
			t.Errorf("%s: validateParamSchema(%s) expected error", name, c)
		}
	}
}

func decodeNumber(t *testing.T, s string) json.Number {
	t.Helper()
	var v any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %s: %v", s, err)
	}
	obj, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected object for %s", s)
	}
	return obj["v"].(json.Number)
}

func TestJSONNumberToInt64(t *testing.T) {
	good := map[string]int64{
		`{"v":0}`:                0,
		`{"v":42}`:               42,
		`{"v":-7}`:               -7,
		`{"v":20.0}`:             20,
		`{"v":1e3}`:              1000,
		`{"v":9007199254740991}`: 9007199254740991,
	}
	for raw, want := range good {
		got, err := jsonNumberToInt64(decodeNumber(t, raw))
		if err != nil || got != want {
			t.Errorf("jsonNumberToInt64(%s) = %d, %v; want %d", raw, got, err, want)
		}
	}
	bad := []string{`{"v":10.5}`, `{"v":1e300}`, `{"v":9007199254740993.5}`}
	for _, raw := range bad {
		if _, err := jsonNumberToInt64(decodeNumber(t, raw)); err == nil {
			t.Errorf("jsonNumberToInt64(%s) expected error", raw)
		}
	}
}

func TestValidateSettingValue(t *testing.T) {
	parse := func(raw string) any {
		var v any
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		return v
	}
	valid := []struct {
		key, raw, want string
	}{
		{"registration_enabled", "true", "true"},
		{"registration_enabled", "false", "false"},
		{"max_upload_mb", "1", "1"},
		{"max_upload_mb", "2048", "2048"},
		{"default_storage_quota_mb", "1", "1"},
		{"default_storage_quota_mb", "999999", "999999"},
		{"max_concurrent_tasks_per_user", "100", "100"},
		{"max_concurrent_tasks_per_api_key", "1", "1"},
		{"asset_retention_days", "365", "365"},
		{"platform_name", `"MLRun AI"`, `"MLRun AI"`},
		{"platform_name", `"x"`, `"x"`},
		{"announcement", `""`, `""`},
		{"announcement", `"hello"`, `"hello"`},
	}
	for _, tc := range valid {
		got, err := validateSettingValue(tc.key, settingSpecs[tc.key], parse(tc.raw))
		if err != nil {
			t.Errorf("%s=%s unexpected error: %v", tc.key, tc.raw, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("%s=%s canonical = %s, want %s", tc.key, tc.raw, got, tc.want)
		}
	}

	invalid := []struct{ key, raw string }{
		{"registration_enabled", `"true"`},
		{"registration_enabled", `1`},
		{"registration_enabled", `null`},
		{"max_upload_mb", `0`},
		{"max_upload_mb", `2049`},
		{"max_upload_mb", `10.5`},
		{"max_upload_mb", `"50"`},
		{"default_storage_quota_mb", `0`},
		{"default_storage_quota_mb", `-5`},
		{"default_storage_quota_mb", `1.2`},
		{"max_concurrent_tasks_per_user", `0`},
		{"max_concurrent_tasks_per_user", `101`},
		{"max_concurrent_tasks_per_api_key", `0`},
		{"max_concurrent_tasks_per_api_key", `101`},
		{"asset_retention_days", `0`},
		{"asset_retention_days", `366`},
		{"platform_name", `""`},
		{"platform_name", `"   "`},
		{"platform_name", `123`},
		{"platform_name", `"` + strings.Repeat("a", 101) + `"`},
		{"announcement", `123`},
		{"announcement", `null`},
		{"announcement", `"` + strings.Repeat("a", 2001) + `"`},
	}
	for _, tc := range invalid {
		if _, err := validateSettingValue(tc.key, settingSpecs[tc.key], parse(tc.raw)); err == nil {
			t.Errorf("%s=%s expected validation error", tc.key, tc.raw)
		}
	}
}

func TestSettingWhitelistExact(t *testing.T) {
	want := []string{
		"announcement", "asset_retention_days", "default_storage_quota_mb",
		"max_concurrent_tasks_per_api_key", "max_concurrent_tasks_per_user",
		"max_upload_mb", "platform_name", "registration_enabled",
	}
	if len(settingSpecs) != len(want) {
		t.Fatalf("whitelist size = %d, want %d", len(settingSpecs), len(want))
	}
	for _, k := range want {
		if _, ok := settingSpecs[k]; !ok {
			t.Errorf("whitelist missing %s", k)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	if got := escapeLike(`100%_a\b`); got != `100\%\_a\\b` {
		t.Errorf("escapeLike = %q", got)
	}
}
