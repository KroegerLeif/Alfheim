package openapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"alfheim/go-shared/openapi/internal/collide"
)

type errBody struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

type Base struct {
	ID string `json:"id"`
}

type Pet struct {
	Base
	Name     string            `json:"name"`
	Kind     string            `json:"kind" enum:"cat,dog"`
	Age      *int              `json:"age"`
	Tags     []string          `json:"tags"`
	Labels   map[string]string `json:"labels,omitempty"`
	Born     time.Time         `json:"born"`
	Raw      json.RawMessage   `json:"raw,omitempty"`
	Photo    []byte            `json:"photo,omitempty"`
	Weight   float64           `json:"weight"`
	Owner    *Owner            `json:"owner"`
	Extra    any               `json:"extra,omitempty"`
	Friends  []Pet             `json:"friends,omitempty"`
	Inline   struct{ N int }   `json:"inline"`
	Other    collide.Pet       `json:"other"`
	Hidden   string            `json:"-"`
	internal string
	Plain    bool
}

type Owner struct {
	Name string `json:"name"`
}

func testDoc() *Document {
	d := New(Info{Title: "Pets", Version: "1.0.0", Description: "Test API"}, errBody{})
	d.AddErrorResponse("Envelope", "ADR 0011 envelope", ErrorEnvelope{})
	d.Add(
		Operation{
			Method: http.MethodGet, Path: "/pets/{id}", ID: "getPet", Summary: "Get a pet",
			Description: "One pet.", Tags: []string{"pets"}, Household: true,
			Query:      []Param{{Name: "limit", Type: 0, Description: "Page size"}, {Name: "q", Type: ""}},
			Responses:  []Response{{Status: http.StatusOK, Body: Pet{}, Headers: map[string]string{"ETag": "Version"}}},
			Errors:     []int{http.StatusNotFound},
			MoreErrors: map[string][]int{"Envelope": {http.StatusForbidden}},
		},
		Operation{
			Method: http.MethodPost, Path: "/pets", ID: "createPet", Summary: "Create",
			Request: Owner{}, RequestContentType: "multipart/form-data",
			Responses: []Response{{Status: http.StatusNoContent}},
			Errors:    []int{http.StatusUnprocessableEntity}, ErrorResponse: "Envelope",
		},
		Operation{
			Method: http.MethodGet, Path: "/pets", ID: "listPets", Summary: "List", Public: true,
			Responses: []Response{{Status: http.StatusOK, Body: []Pet{}}},
		},
		Operation{
			Method: http.MethodGet, Path: "/stream", ID: "stream", Summary: "Stream",
			Responses: []Response{{Status: http.StatusOK, Body: "", ContentType: "text/event-stream", Description: "Events"}},
		},
	)
	return d
}

func schemaOf(t *testing.T, built map[string]any, name string) map[string]any {
	t.Helper()
	s, ok := built["components"].(map[string]any)["schemas"].(map[string]any)[name].(map[string]any)
	if !ok {
		t.Fatalf("schema %s missing", name)
	}
	return s
}

func TestBuildReflectsTypes(t *testing.T) {
	built := testDoc().Build()
	pet := schemaOf(t, built, "Pet")
	props := pet["properties"].(map[string]any)
	checks := map[string]string{
		"id": `{"type":"string"}`, "kind": `{"enum":["cat","dog"],"type":"string"}`,
		"age": `{"type":["integer","null"]}`, "tags": `{"items":{"type":"string"},"type":["array","null"]}`,
		"labels": `{"additionalProperties":{"type":"string"},"type":"object"}`,
		"born":   `{"format":"date-time","type":"string"}`, "raw": `{}`,
		"photo": `{"contentEncoding":"base64","type":"string"}`, "weight": `{"type":"number"}`,
		"owner": `{"oneOf":[{"$ref":"#/components/schemas/Owner"},{"type":"null"}]}`,
		"extra": `{}`, "friends": `{"items":{"$ref":"#/components/schemas/Pet"},"type":"array"}`,
		"inline": `{"properties":{"N":{"type":"integer"}},"required":["N"],"type":"object"}`,
		"other":  `{"$ref":"#/components/schemas/CollidePet"}`, "Plain": `{"type":"boolean"}`,
	}
	for name, want := range checks {
		got, _ := json.Marshal(props[name])
		if string(got) != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	for _, absent := range []string{"Hidden", "internal", "-"} {
		if _, ok := props[absent]; ok {
			t.Errorf("%s must not be documented", absent)
		}
	}
	req, _ := json.Marshal(pet["required"])
	if string(req) != `["id","name","kind","age","tags","born","weight","owner","inline","other","Plain"]` {
		t.Errorf("required = %s", req)
	}
	op := built["paths"].(map[string]any)["/pets/{id}"].(map[string]any)["get"].(map[string]any)
	got, _ := json.Marshal(op["parameters"])
	if !strings.Contains(string(got), `"in":"path"`) || !strings.Contains(string(got), "HouseholdID") || !strings.Contains(string(got), `"description":"Page size"`) {
		t.Errorf("parameters = %s", got)
	}
	resp := op["responses"].(map[string]any)
	if _, ok := resp["401"]; !ok {
		t.Error("401 must be added to authenticated operations")
	}
	list := built["paths"].(map[string]any)["/pets"].(map[string]any)["get"].(map[string]any)
	if _, ok := list["responses"].(map[string]any)["401"]; ok || list["security"] == nil {
		t.Error("public operations override security and do not answer 401")
	}
}

func TestYAMLIsStableAndOrdered(t *testing.T) {
	a, err := testDoc().YAML()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := testDoc().YAML()
	if string(a) != string(b) {
		t.Fatal("YAML output must be deterministic")
	}
	lines := strings.Split(string(a), "\n")
	if !strings.HasPrefix(lines[0], "# Generated") || lines[1] != "openapi: 3.1.0" || lines[2] != "info:" {
		t.Fatalf("unexpected head:\n%s", strings.Join(lines[:3], "\n"))
	}
	if !strings.Contains(string(a), "text/event-stream") || !strings.Contains(string(a), "multipart/form-data") {
		t.Fatal("content types missing")
	}
}

func TestCheckCommitted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "openapi.yaml")
	if err := testDoc().CheckCommitted(path); err == nil {
		t.Fatal("missing file must fail")
	}
	out, _ := testDoc().YAML()
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := testDoc().CheckCommitted(path); err != nil {
		t.Fatalf("fresh spec: %v", err)
	}
	if err := os.WriteFile(path, append(out, '#'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := testDoc().CheckCommitted(path); err == nil || !strings.Contains(err.Error(), "make openapi") {
		t.Fatalf("drift must fail, got %v", err)
	}
}

func TestUnsupportedTypePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	newSchemaSet().of(reflect.TypeFor[chan int]())
}

func TestHelpers(t *testing.T) {
	if capitalize("") != "" || capitalize("pkg") != "Pkg" {
		t.Fatal("capitalize")
	}
	if sanitize("Page[pkg.Item]") != "Pagepkg.Item" {
		t.Fatal("sanitize")
	}
	any := map[string]any{}
	if got := nullable(any); len(got) != 0 {
		t.Fatal("nullable of any stays any")
	}
	if typeOf(reflect.TypeFor[int]()) != reflect.TypeFor[int]() {
		t.Fatal("typeOf must pass reflect.Type through")
	}
}
