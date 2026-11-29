package openapi

import (
	"net/http"
	"strings"
	"testing"
)

const validPet = `{"id":"1","name":"Rex","kind":"dog","age":null,"tags":["a"],"born":"2026-01-01T00:00:00Z",
"weight":3.5,"owner":{"name":"Ann"},"labels":{"k":"v"},"friends":[],"inline":{"N":1},"other":{"tag":"x"},"Plain":true}`

func TestValidateResponse(t *testing.T) {
	d := testDoc()
	cases := []struct {
		name, method, path string
		status             int
		body               string
		wantErr            string
	}{
		{"valid", "GET", "/pets/{id}", 200, validPet, ""},
		{"error envelope", "GET", "/pets/{id}", 404, `{"error":"not_found","message":"x"}`, ""},
		{"named error", "POST", "/pets", 422, `{"detail":{"code":"validation_error","message":"x","errors":[{"field":"a","message":"b"}]}}`, ""},
		{"named error wrong shape", "POST", "/pets", 422, `{"error":"x","message":"y"}`, "missing required property \"detail\""},
		{"more errors", "GET", "/pets/{id}", 403, `{"detail":{"code":"household_forbidden","message":"x"}}`, ""},
		{"list", "GET", "/pets", 200, "[" + validPet + "]", ""},
		{"no body documented, empty", "POST", "/pets", 204, "", ""},
		{"no body documented, body sent", "POST", "/pets", 204, `{}`, "documents no JSON body"},
		{"unknown path", "GET", "/nope", 200, `{}`, "path /nope"},
		{"unknown method", "DELETE", "/pets", 200, `{}`, "DELETE /pets"},
		{"unknown status", "GET", "/pets", 500, `{}`, "status 500"},
		{"not json", "GET", "/pets", 200, `{`, "not JSON"},
		{"extra property", "GET", "/pets/{id}", 404, `{"error":"x","message":"y","z":1}`, `undocumented property "z"`},
		{"missing property", "GET", "/pets/{id}", 404, `{"error":"x"}`, `missing required property "message"`},
		{"wrong type", "GET", "/pets", 200, `{}`, "got object, want array"},
		{"bad enum", "GET", "/pets/{id}", 200, strings.Replace(validPet, `"dog"`, `"cow"`, 1), "is not one of"},
		{"bad item", "GET", "/pets", 200, `[1]`, "$[0]"},
		{"bad map value", "GET", "/pets/{id}", 200, strings.Replace(validPet, `"k":"v"`, `"k":1`, 1), "$.labels.k"},
		{"bad nested", "GET", "/pets/{id}", 200, strings.Replace(validPet, `{"name":"Ann"}`, `5`, 1), "no documented variant"},
		{"integer not number", "GET", "/pets/{id}", 200, strings.Replace(validPet, `{"N":1}`, `{"N":1.5}`, 1), "got number, want integer"},
		{"integer accepted as number", "GET", "/pets/{id}", 200, strings.Replace(validPet, `3.5`, `3`, 1), ""},
		{"bad bool", "GET", "/pets/{id}", 200, strings.Replace(validPet, `"Plain":true`, `"Plain":"x"`, 1), "got string"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := d.ValidateResponse(tc.method, tc.path, tc.status, []byte(tc.body))
			if tc.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidateEventStreamHasNoJSON(t *testing.T) {
	if err := testDoc().ValidateResponse(http.MethodGet, "/stream", 200, []byte("data: x\n\n")); err == nil {
		t.Fatal("an event stream is not a JSON body")
	}
}
