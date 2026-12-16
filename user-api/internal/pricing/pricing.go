// Package pricing implements task parameter validation against model
// param_schema definitions and deterministic price computation from the
// model version base price plus matching price rules.
package pricing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParamDef is a single parameter definition from a model version's param_schema.
type ParamDef struct {
	Key      string
	Label    string
	Type     string // select | number | boolean | text
	Required bool
	Default  json.RawMessage
	Options  []string
	Min      *float64
	Max      *float64
}

// PriceRule is a parameter-based price surcharge.
type PriceRule struct {
	ParamKey    string `json:"param_key"`
	ParamValue  string `json:"param_value"`
	PriceMicros int64  `json:"price_micros"`
}

// rawParamDef mirrors the JSON schema shape with flexible option/default types.
type rawParamDef struct {
	Key      string            `json:"key"`
	Label    string            `json:"label"`
	Type     string            `json:"type"`
	Required bool              `json:"required"`
	Default  json.RawMessage   `json:"default"`
	Options  []json.RawMessage `json:"options"`
	Min      *float64          `json:"min"`
	Max      *float64          `json:"max"`
}

// ParseSchema parses a param_schema JSON array. An empty input yields an empty
// schema.
func ParseSchema(raw []byte) ([]ParamDef, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var rawDefs []rawParamDef
	if err := json.Unmarshal(trimmed, &rawDefs); err != nil {
		return nil, fmt.Errorf("parse param_schema: %w", err)
	}
	defs := make([]ParamDef, 0, len(rawDefs))
	for _, rd := range rawDefs {
		if rd.Key == "" {
			return nil, fmt.Errorf("param_schema contains a parameter without key")
		}
		d := ParamDef{
			Key:      rd.Key,
			Label:    rd.Label,
			Type:     rd.Type,
			Required: rd.Required,
			Default:  rd.Default,
			Min:      rd.Min,
			Max:      rd.Max,
		}
		for _, opt := range rd.Options {
			v, err := decodeJSONValue(opt)
			if err != nil {
				return nil, fmt.Errorf("parameter %q has invalid option: %w", rd.Key, err)
			}
			d.Options = append(d.Options, StringValue(v))
		}
		defs = append(defs, d)
	}
	return defs, nil
}

// ValidateParams validates input parameters against the schema, fills in
// defaults for missing values and returns the normalized resolved map.
//
// Rules:
//   - unknown keys are rejected;
//   - missing required parameters without a default are rejected;
//   - select values must match one of the stringified options and are stored
//     as strings;
//   - number values must be JSON numbers within [min, max] and are stored as
//     numbers;
//   - boolean values must be JSON booleans;
//   - text values must be strings.
func ValidateParams(schemaRaw []byte, input map[string]any) (map[string]any, error) {
	defs, err := ParseSchema(schemaRaw)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]ParamDef, len(defs))
	for _, d := range defs {
		byKey[d.Key] = d
	}
	for k := range input {
		if _, ok := byKey[k]; !ok {
			return nil, fmt.Errorf("unknown parameter %q", k)
		}
	}
	resolved := make(map[string]any, len(defs))
	for _, def := range defs {
		rawVal, present := input[def.Key]
		if present && rawVal == nil {
			present = false
		}
		var val any
		if !present {
			if !hasDefault(def.Default) {
				if def.Required {
					return nil, fmt.Errorf("missing required parameter %q", def.Key)
				}
				continue
			}
			defVal, err := decodeJSONValue(def.Default)
			if err != nil {
				return nil, fmt.Errorf("parameter %q has invalid default: %w", def.Key, err)
			}
			val = defVal
		} else {
			val = rawVal
		}
		normalized, err := coerceValue(def, val)
		if err != nil {
			return nil, err
		}
		resolved[def.Key] = normalized
	}
	return resolved, nil
}

func hasDefault(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && !bytes.Equal(t, []byte("null"))
}

func coerceValue(def ParamDef, val any) (any, error) {
	switch def.Type {
	case "select":
		s, ok := stringifyForSelect(val)
		if !ok {
			return nil, fmt.Errorf("parameter %q must be a string option", def.Key)
		}
		for _, opt := range def.Options {
			if s == opt {
				return s, nil
			}
		}
		return nil, fmt.Errorf("parameter %q must be one of [%s]", def.Key, strings.Join(def.Options, ", "))
	case "number":
		f, ok := toNumber(val)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("parameter %q must be a number", def.Key)
		}
		if def.Min != nil && f < *def.Min {
			return nil, fmt.Errorf("parameter %q must be >= %s", def.Key, strconv.FormatFloat(*def.Min, 'f', -1, 64))
		}
		if def.Max != nil && f > *def.Max {
			return nil, fmt.Errorf("parameter %q must be <= %s", def.Key, strconv.FormatFloat(*def.Max, 'f', -1, 64))
		}
		return f, nil
	case "boolean":
		b, ok := val.(bool)
		if !ok {
			return nil, fmt.Errorf("parameter %q must be a boolean", def.Key)
		}
		return b, nil
	case "text":
		s, ok := val.(string)
		if !ok {
			return nil, fmt.Errorf("parameter %q must be a string", def.Key)
		}
		return s, nil
	default:
		return nil, fmt.Errorf("parameter %q has unsupported type %q", def.Key, def.Type)
	}
}

// stringifyForSelect converts scalar JSON values to their option string form.
func stringifyForSelect(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case json.Number:
		return t.String(), true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32), true
	case int:
		return strconv.Itoa(t), true
	case int64:
		return strconv.FormatInt(t, 10), true
	case int32:
		return strconv.FormatInt(int64(t), 10), true
	case bool:
		return strconv.FormatBool(t), true
	default:
		return "", false
	}
}

func toNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case int32:
		return float64(t), true
	default:
		return 0, false
	}
}

// StringValue renders a parameter value the way it is matched against
// price_rules.param_value (select strings as-is, numbers without trailing
// zeros, booleans as "true"/"false").
func StringValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprint(t)
	}
}

// ComputePrice returns the total price (base + matching rules) and the rules
// that matched. A rule matches when resolved[rule.ParamKey] stringifies
// exactly to rule.ParamValue.
func ComputePrice(basePriceMicros int64, rules []PriceRule, resolved map[string]any) (int64, []PriceRule) {
	total := basePriceMicros
	matched := make([]PriceRule, 0)
	for _, r := range rules {
		val, ok := resolved[r.ParamKey]
		if !ok {
			continue
		}
		if StringValue(val) == r.ParamValue {
			total += r.PriceMicros
			matched = append(matched, r)
		}
	}
	return total, matched
}

func decodeJSONValue(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}
