package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// CheckCommitted fails when the committed spec at path differs from a fresh
// build, so a DTO change without `make openapi` breaks the backend's tests.
func (d *Document) CheckCommitted(path string) error {
	want, err := d.YAML()
	if err != nil {
		return err
	}
	got, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("openapi: read committed spec: %w", err)
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("openapi: %s is out of date; run `make openapi`", path)
	}
	return nil
}

// ValidateResponse checks a JSON body against the schema documented for the
// operation at method and path template (e.g. "/api/v1/households/{id}") and
// status. It is strict: a property the schema does not list is an error, so a
// handler that adds or renames a field fails its contract test.
func (d *Document) ValidateResponse(method, path string, status int, body []byte) error {
	built := d.Build()
	components := built["components"].(map[string]any)
	item, ok := built["paths"].(map[string]any)[path].(map[string]any)
	if !ok {
		return fmt.Errorf("openapi: path %s is not documented", path)
	}
	op, ok := item[strings.ToLower(method)].(map[string]any)
	if !ok {
		return fmt.Errorf("openapi: %s %s is not documented", method, path)
	}
	resp, ok := op["responses"].(map[string]any)[strconv.Itoa(status)].(map[string]any)
	if !ok {
		return fmt.Errorf("openapi: %s %s does not document status %d", method, path, status)
	}
	if ref, isRef := resp["$ref"].(string); isRef {
		resp = components["responses"].(map[string]any)[strings.TrimPrefix(ref, "#/components/responses/")].(map[string]any)
	}
	content, _ := resp["content"].(map[string]any)
	media, ok := content["application/json"].(map[string]any)
	if !ok {
		if len(bytes.TrimSpace(body)) == 0 {
			return nil
		}
		return fmt.Errorf("openapi: %s %s %d documents no JSON body", method, path, status)
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return fmt.Errorf("openapi: response is not JSON: %w", err)
	}
	v := validator{schemas: components["schemas"].(map[string]any)}
	return v.check(media["schema"].(map[string]any), value, "$")
}

type validator struct {
	schemas map[string]any
}

func (v validator) check(schema map[string]any, value any, at string) error {
	if ref, ok := schema["$ref"].(string); ok {
		return v.check(v.schemas[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any), value, at)
	}
	if variants, ok := schema["oneOf"].([]any); ok {
		for _, variant := range variants {
			if v.check(variant.(map[string]any), value, at) == nil {
				return nil
			}
		}
		return fmt.Errorf("%s: matches no documented variant", at)
	}
	types := schemaTypes(schema)
	if len(types) == 0 {
		return nil // any JSON value
	}
	if enum, ok := schema["enum"].([]any); ok && value != nil && !slices.Contains(enum, value) {
		return fmt.Errorf("%s: %v is not one of %v", at, value, enum)
	}
	got := jsonType(value)
	if !slices.Contains(types, got) && !(got == "integer" && slices.Contains(types, "number")) {
		return fmt.Errorf("%s: got %s, want %s", at, got, strings.Join(types, " or "))
	}
	switch val := value.(type) {
	case map[string]any:
		return v.object(schema, val, at)
	case []any:
		items, _ := schema["items"].(map[string]any)
		for i, item := range val {
			if err := v.check(items, item, fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v validator) object(schema, val map[string]any, at string) error {
	if extra, ok := schema["additionalProperties"].(map[string]any); ok {
		for _, key := range sortedKeys(val) {
			if err := v.check(extra, val[key], at+"."+key); err != nil {
				return err
			}
		}
		return nil
	}
	props, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	for _, name := range required {
		if _, ok := val[name.(string)]; !ok {
			return fmt.Errorf("%s: missing required property %q", at, name)
		}
	}
	for _, key := range sortedKeys(val) {
		prop, ok := props[key].(map[string]any)
		if !ok {
			return fmt.Errorf("%s: undocumented property %q", at, key)
		}
		if err := v.check(prop, val[key], at+"."+key); err != nil {
			return err
		}
	}
	return nil
}

func schemaTypes(schema map[string]any) []string {
	switch t := schema["type"].(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, item.(string))
		}
		return out
	}
	return nil
}

func jsonType(value any) string {
	switch val := value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if val == math.Trunc(val) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	default:
		return "object"
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
