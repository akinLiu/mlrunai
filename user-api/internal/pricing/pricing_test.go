package pricing

import (
	"encoding/json"
	"testing"
)

const sampleSchema = `[
  {"key":"size","label":"Size","type":"select","required":true,"default":"1024x1024","options":["512x512","1024x1024"]},
  {"key":"count","label":"Count","type":"select","required":false,"default":"1","options":["1","2","3"]},
  {"key":"steps","label":"Steps","type":"number","required":false,"default":20,"min":1,"max":50},
  {"key":"seed","label":"Seed","type":"number","required":false,"min":1},
  {"key":"hires","label":"Hires","type":"boolean","required":false,"default":false},
  {"key":"negative","label":"Negative","type":"text","required":false}
]`

func TestValidateParamsDefaults(t *testing.T) {
	resolved, err := ValidateParams([]byte(sampleSchema), map[string]any{})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	if resolved["size"] != "1024x1024" {
		t.Fatalf("size default = %v", resolved["size"])
	}
	if resolved["count"] != "1" {
		t.Fatalf("count default = %v", resolved["count"])
	}
	if resolved["steps"] != float64(20) {
		t.Fatalf("steps default = %v (%T)", resolved["steps"], resolved["steps"])
	}
	if resolved["hires"] != false {
		t.Fatalf("hires default = %v", resolved["hires"])
	}
	if _, ok := resolved["seed"]; ok {
		t.Fatalf("seed should not have a default: %v", resolved["seed"])
	}
	if _, ok := resolved["negative"]; ok {
		t.Fatalf("negative should be absent: %v", resolved["negative"])
	}
}

func TestValidateParamsSelectCoercionAndOverride(t *testing.T) {
	// Numeric JSON value for a select is stringified and matched against options.
	resolved, err := ValidateParams([]byte(sampleSchema), map[string]any{
		"size":     "512x512",
		"count":    float64(2),
		"steps":    float64(30),
		"hires":    true,
		"negative": "blurry",
	})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	if resolved["size"] != "512x512" || resolved["count"] != "2" || resolved["steps"] != float64(30) ||
		resolved["hires"] != true || resolved["negative"] != "blurry" {
		t.Fatalf("resolved = %#v", resolved)
	}
}

func TestValidateParamsErrors(t *testing.T) {
	cases := []struct {
		name  string
		input map[string]any
	}{
		{"unknown key", map[string]any{"size": "512x512", "bogus": 1}},
		{"missing required", map[string]any{"size": "512x512"}},
		{"invalid select option", map[string]any{"size": "256x256"}},
		{"number below min", map[string]any{"size": "512x512", "steps": float64(0)}},
		{"number above max", map[string]any{"size": "512x512", "steps": float64(51)}},
		{"number wrong type", map[string]any{"size": "512x512", "steps": "many"}},
		{"boolean wrong type", map[string]any{"size": "512x512", "hires": "yes"}},
		{"text wrong type", map[string]any{"size": "512x512", "negative": float64(5)}},
		{"select wrong type", map[string]any{"size": map[string]any{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := tc.input
			if tc.name == "missing required" {
				// Drop the defaulted required param by using a schema without default.
				schema := `[{"key":"prompt2","type":"text","required":true}]`
				if _, err := ValidateParams([]byte(schema), input); err == nil {
					t.Fatal("expected error for missing required parameter")
				}
				return
			}
			if _, err := ValidateParams([]byte(sampleSchema), input); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestValidateParamsEmptySchema(t *testing.T) {
	for _, raw := range []string{"", "[]", "null", "  "} {
		resolved, err := ValidateParams([]byte(raw), map[string]any{})
		if err != nil {
			t.Fatalf("schema %q: %v", raw, err)
		}
		if len(resolved) != 0 {
			t.Fatalf("schema %q resolved = %v", raw, resolved)
		}
	}
	if _, err := ValidateParams([]byte("[]"), map[string]any{"x": 1}); err == nil {
		t.Fatal("expected unknown parameter error with empty schema")
	}
}

func TestParseSchemaErrors(t *testing.T) {
	if _, err := ParseSchema([]byte(`not json`)); err == nil {
		t.Fatal("expected parse error")
	}
	if _, err := ParseSchema([]byte(`[{"type":"text"}]`)); err == nil {
		t.Fatal("expected error for missing key")
	}
}

func TestStringValue(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"abc", "abc"},
		{float64(2), "2"},
		{float64(2.5), "2.5"},
		{float64(1024), "1024"},
		{true, "true"},
		{false, "false"},
		{json.Number("7"), "7"},
		{int64(42), "42"},
	}
	for _, tc := range cases {
		if got := StringValue(tc.in); got != tc.want {
			t.Errorf("StringValue(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestComputePrice(t *testing.T) {
	rules := []PriceRule{
		{ParamKey: "count", ParamValue: "2", PriceMicros: 40000},
		{ParamKey: "count", ParamValue: "3", PriceMicros: 80000},
		{ParamKey: "size", ParamValue: "1024x1024", PriceMicros: 0},
		{ParamKey: "hires", ParamValue: "true", PriceMicros: 15000},
	}

	total, matched := ComputePrice(40000, rules, map[string]any{"count": "2", "size": "1024x1024", "hires": false})
	if total != 80000 {
		t.Fatalf("total = %d, want 80000", total)
	}
	if len(matched) != 2 || matched[0].ParamKey != "count" || matched[1].ParamKey != "size" {
		t.Fatalf("matched = %+v", matched)
	}

	total, matched = ComputePrice(40000, rules, map[string]any{"count": float64(3), "hires": true})
	if total != 40000+80000+15000 {
		t.Fatalf("total = %d", total)
	}
	if len(matched) != 2 {
		t.Fatalf("matched = %+v", matched)
	}

	total, matched = ComputePrice(40000, rules, map[string]any{"count": "1"})
	if total != 40000 {
		t.Fatalf("total = %d, want base only", total)
	}
	if matched == nil || len(matched) != 0 {
		t.Fatalf("matched should be empty non-nil slice, got %#v", matched)
	}

	total, matched = ComputePrice(0, nil, map[string]any{})
	if total != 0 || len(matched) != 0 {
		t.Fatalf("empty rules: total=%d matched=%v", total, matched)
	}
}
