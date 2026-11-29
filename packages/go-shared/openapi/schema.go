package openapi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"
)

var (
	timeType       = reflect.TypeFor[time.Time]()
	rawMessageType = reflect.TypeFor[json.RawMessage]()
)

// schemaSet reflects Go types into JSON Schema and collects named structs as
// reusable components.
type schemaSet struct {
	schemas map[string]any
	names   map[reflect.Type]string
}

func newSchemaSet() *schemaSet {
	return &schemaSet{schemas: map[string]any{}, names: map[reflect.Type]string{}}
}

func typeOf(v any) reflect.Type {
	if t, ok := v.(reflect.Type); ok {
		return t
	}
	return reflect.TypeOf(v)
}

// of returns the schema for t; named structs become $ref components.
func (s *schemaSet) of(t reflect.Type) map[string]any {
	switch t {
	case timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case rawMessageType:
		return map[string]any{}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return nullable(s.of(t.Elem()))
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return map[string]any{"type": "string", "contentEncoding": "base64"}
		}
		return map[string]any{"type": "array", "items": s.of(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": s.of(t.Elem())}
	case reflect.Interface:
		return map[string]any{}
	case reflect.Struct:
		if t.Name() == "" {
			return s.object(t)
		}
		return map[string]any{"$ref": "#/components/schemas/" + s.component(t)}
	}
	panic(fmt.Sprintf("openapi: unsupported type %s", t))
}

// component registers t once under a unique name and returns the name.
func (s *schemaSet) component(t reflect.Type) string {
	if name, ok := s.names[t]; ok {
		return name
	}
	name := sanitize(t.Name())
	if _, taken := s.schemas[name]; taken {
		pkg := t.PkgPath()[strings.LastIndex(t.PkgPath(), "/")+1:]
		name = sanitize(capitalize(pkg) + t.Name())
	}
	s.names[t] = name
	s.schemas[name] = map[string]any{} // reserve: breaks recursion
	s.schemas[name] = s.object(t)
	return name
}

// object reflects a struct the way encoding/json encodes it.
func (s *schemaSet) object(t reflect.Type) map[string]any {
	props := map[string]any{}
	required := []any{}
	s.fields(t, props, &required)
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func (s *schemaSet) fields(t reflect.Type, props map[string]any, required *[]any) {
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" || (!f.IsExported() && !f.Anonymous) {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			s.fields(f.Type, props, required)
			continue
		}
		if name == "" {
			name = f.Name
		}
		omit := strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero")
		schema := s.of(f.Type)
		// encoding/json writes a nil slice or map as null unless omitted.
		if !omit && (f.Type.Kind() == reflect.Slice || f.Type.Kind() == reflect.Map) && f.Type != rawMessageType {
			schema = nullable(schema)
		}
		if enum := f.Tag.Get("enum"); enum != "" {
			var values []any
			for _, v := range strings.Split(enum, ",") {
				values = append(values, v)
			}
			schema["enum"] = values
		}
		props[name] = schema
		if !omit {
			*required = append(*required, name)
		}
	}
}

// nullable lets a schema also accept JSON null.
func nullable(schema map[string]any) map[string]any {
	switch typ := schema["type"].(type) {
	case string:
		out := clone(schema)
		out["type"] = []any{typ, "null"}
		return out
	case nil:
		if _, ok := schema["$ref"]; ok {
			return map[string]any{"oneOf": []any{schema, map[string]any{"type": "null"}}}
		}
	}
	return schema
}

func clone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// sanitize keeps component names to the characters OpenAPI allows.
func sanitize(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '-' {
			return r
		}
		return -1
	}, name)
}
