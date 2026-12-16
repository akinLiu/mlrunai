package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

var slugRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var (
	validProtocols = map[string]bool{
		"openai_images": true,
		"google_gemini": true,
		"happywan":      true,
		"magi2":         true,
	}
	validSupplierStatuses = map[string]bool{"active": true, "disabled": true}
	validModelStatuses    = map[string]bool{"active": true, "archived": true}
	validVersionStatuses  = map[string]bool{"draft": true, "active": true, "archived": true}
	validModalities       = map[string]bool{"image": true, "video": true}
	validUserRoles        = map[string]bool{"user": true, "admin": true, "super_admin": true}
	validUserStatuses     = map[string]bool{"active": true, "disabled": true}
	validTaskStatuses     = map[string]bool{
		"pending": true, "queued": true, "running": true, "storing": true,
		"succeeded": true, "failed": true, "canceled": true, "verifying": true,
	}
	validLedgerTypes = map[string]bool{
		"grant": true, "freeze": true, "settle": true, "refund": true, "adjust": true,
	}
	validParamTypes = map[string]bool{
		"select": true, "number": true, "boolean": true, "text": true,
	}
)

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// isUniqueViolation reports whether err is a PostgreSQL unique_violation (23505).
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// validateSlug checks the shared code/slug format: ^[a-z0-9][a-z0-9-]*$.
func validateSlug(field, value string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", fmt.Errorf("%s is required", field)
	}
	if runeLen(v) > 100 {
		return "", fmt.Errorf("%s must be at most 100 characters", field)
	}
	if !slugRegex.MatchString(v) {
		return "", fmt.Errorf("%s must match ^[a-z0-9][a-z0-9-]*$", field)
	}
	return v, nil
}

func validateProtocol(value string) (string, error) {
	v := strings.TrimSpace(value)
	if !validProtocols[v] {
		return "", errors.New("protocol must be one of openai_images, google_gemini, happywan, magi2")
	}
	return v, nil
}

// validateBaseURL requires an absolute http or https URL with a host.
func validateBaseURL(value string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", errors.New("base_url is required")
	}
	u, err := url.Parse(v)
	if err != nil {
		return "", errors.New("base_url must be a valid http or https URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("base_url must use http or https")
	}
	if u.Host == "" {
		return "", errors.New("base_url must include a host")
	}
	return v, nil
}

// isJSONObject reports whether raw is a JSON object (not null, array, etc.).
func isJSONObject(raw []byte) bool {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(t, &obj); err != nil {
		return false
	}
	return obj != nil
}

// presentJSON returns the trimmed raw bytes, or nil when the field is absent or null.
func presentJSON(raw json.RawMessage) []byte {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	return t
}

// validateJSONObjectField validates an optional JSON-object field. Absent/null
// falls back to fallback; anything that is not a JSON object is rejected.
func validateJSONObjectField(field string, raw json.RawMessage, fallback json.RawMessage) (json.RawMessage, error) {
	t := presentJSON(raw)
	if t == nil {
		return fallback, nil
	}
	if !isJSONObject(t) {
		return nil, fmt.Errorf("%s must be a JSON object", field)
	}
	return json.RawMessage(t), nil
}

// validateParamSchema validates a param_schema JSON array and returns the
// original (trimmed) JSON on success.
//
// Rules per item: object with non-empty unique key, non-empty label,
// type in select|number|boolean|text, optional boolean required, optional
// default, select requires a non-empty options array of non-empty strings,
// number may carry numeric min/max (min <= max).
func validateParamSchema(raw []byte) (json.RawMessage, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '[' {
		return nil, errors.New("param_schema must be a JSON array")
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.UseNumber()
	var items []any
	if err := dec.Decode(&items); err != nil {
		return nil, errors.New("param_schema must be a JSON array")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("param_schema contains trailing data")
	}
	if items == nil {
		return nil, errors.New("param_schema must be a JSON array")
	}

	seenKeys := map[string]bool{}
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok || obj == nil {
			return nil, fmt.Errorf("param_schema[%d] must be an object", i)
		}

		keyRaw, ok := obj["key"]
		key, isStr := keyRaw.(string)
		if !ok || !isStr || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("param_schema[%d].key must be a non-empty string", i)
		}
		if runeLen(key) > 100 {
			return nil, fmt.Errorf("param_schema[%d].key must be at most 100 characters", i)
		}
		if seenKeys[key] {
			return nil, fmt.Errorf("param_schema[%d].key %q is duplicated", i, key)
		}
		seenKeys[key] = true

		labelRaw, ok := obj["label"]
		label, isStr := labelRaw.(string)
		if !ok || !isStr || strings.TrimSpace(label) == "" {
			return nil, fmt.Errorf("param_schema[%d].label must be a non-empty string", i)
		}
		if runeLen(label) > 200 {
			return nil, fmt.Errorf("param_schema[%d].label must be at most 200 characters", i)
		}

		typeRaw, _ := obj["type"]
		typ, isStr := typeRaw.(string)
		if !isStr || !validParamTypes[typ] {
			return nil, fmt.Errorf("param_schema[%d].type must be one of select, number, boolean, text", i)
		}

		if reqRaw, exists := obj["required"]; exists && reqRaw != nil {
			if _, isBool := reqRaw.(bool); !isBool {
				return nil, fmt.Errorf("param_schema[%d].required must be a boolean", i)
			}
		}

		optionsRaw, hasOptions := obj["options"]
		if hasOptions && optionsRaw != nil {
			options, ok := optionsRaw.([]any)
			if !ok {
				return nil, fmt.Errorf("param_schema[%d].options must be an array of strings", i)
			}
			if typ == "select" && len(options) == 0 {
				return nil, fmt.Errorf("param_schema[%d].options must not be empty for select", i)
			}
			for j, optRaw := range options {
				opt, isStr := optRaw.(string)
				if !isStr || strings.TrimSpace(opt) == "" {
					return nil, fmt.Errorf("param_schema[%d].options[%d] must be a non-empty string", i, j)
				}
			}
		} else if typ == "select" {
			return nil, fmt.Errorf("param_schema[%d].options is required for select", i)
		}

		var minVal, maxVal *float64
		for _, bound := range []string{"min", "max"} {
			boundRaw, exists := obj[bound]
			if !exists || boundRaw == nil {
				continue
			}
			num, ok := boundRaw.(json.Number)
			if !ok {
				return nil, fmt.Errorf("param_schema[%d].%s must be a number", i, bound)
			}
			f, err := strconv.ParseFloat(num.String(), 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, fmt.Errorf("param_schema[%d].%s must be a number", i, bound)
			}
			if bound == "min" {
				minVal = &f
			} else {
				maxVal = &f
			}
		}
		if minVal != nil && maxVal != nil && *minVal > *maxVal {
			return nil, fmt.Errorf("param_schema[%d].min must not be greater than max", i)
		}
	}
	return json.RawMessage(t), nil
}

// int32Range validates that an integer fits in a PostgreSQL INTEGER column.
func int32Range(field string, v int) error {
	if int64(v) < math.MinInt32 || int64(v) > math.MaxInt32 {
		return fmt.Errorf("%s is out of range", field)
	}
	return nil
}

// ---- Settings validation ---------------------------------------------------

type settingKind int

const (
	settingKindBool settingKind = iota
	settingKindInt
	settingKindString
)

type settingSpec struct {
	kind           settingKind
	minInt, maxInt int64
	minLen, maxLen int
	nonBlankString bool
}

// settingSpecs is the exact whitelist of platform settings.
var settingSpecs = map[string]settingSpec{
	"registration_enabled":             {kind: settingKindBool},
	"max_upload_mb":                    {kind: settingKindInt, minInt: 1, maxInt: 2048},
	"default_storage_quota_mb":         {kind: settingKindInt, minInt: 1, maxInt: math.MaxInt64},
	"max_concurrent_tasks_per_user":    {kind: settingKindInt, minInt: 1, maxInt: 100},
	"max_concurrent_tasks_per_api_key": {kind: settingKindInt, minInt: 1, maxInt: 100},
	"asset_retention_days":             {kind: settingKindInt, minInt: 1, maxInt: 365},
	"platform_name":                    {kind: settingKindString, minLen: 1, maxLen: 100, nonBlankString: true},
	"announcement":                     {kind: settingKindString, minLen: 0, maxLen: 2000},
}

// jsonNumberToInt64 converts a JSON number to int64, accepting integral values
// written with a fractional part (e.g. 20.0) but rejecting non-integral ones.
func jsonNumberToInt64(n json.Number) (int64, error) {
	s := n.String()
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, errors.New("not an integer")
	}
	// Bound to the exactly-representable float64 integer range before conversion.
	const maxSafe = 1 << 53
	if f < -maxSafe || f > maxSafe {
		return 0, errors.New("not an integer")
	}
	return int64(f), nil
}

// validateSettingValue validates a decoded setting value against its spec and
// returns its canonical JSON encoding.
func validateSettingValue(key string, spec settingSpec, value any) (json.RawMessage, error) {
	switch spec.kind {
	case settingKindBool:
		b, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("%s must be a boolean", key)
		}
		return json.Marshal(b)

	case settingKindInt:
		num, ok := value.(json.Number)
		if !ok {
			return nil, fmt.Errorf("%s must be an integer", key)
		}
		n, err := jsonNumberToInt64(num)
		if err != nil {
			return nil, fmt.Errorf("%s must be an integer", key)
		}
		if n < spec.minInt || n > spec.maxInt {
			if spec.maxInt == math.MaxInt64 {
				return nil, fmt.Errorf("%s must be at least %d", key, spec.minInt)
			}
			return nil, fmt.Errorf("%s must be between %d and %d", key, spec.minInt, spec.maxInt)
		}
		return json.Marshal(n)

	case settingKindString:
		s, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%s must be a string", key)
		}
		if spec.nonBlankString && strings.TrimSpace(s) == "" {
			return nil, fmt.Errorf("%s must not be empty", key)
		}
		l := runeLen(s)
		if l < spec.minLen || l > spec.maxLen {
			if spec.minLen == 0 {
				return nil, fmt.Errorf("%s must be at most %d characters", key, spec.maxLen)
			}
			return nil, fmt.Errorf("%s must be between %d and %d characters", key, spec.minLen, spec.maxLen)
		}
		return json.Marshal(s)
	}
	return nil, fmt.Errorf("unsupported setting %s", key)
}
