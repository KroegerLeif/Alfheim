// Package openapi builds the committed OpenAPI 3.1 contract of a Go backend
// from its Go types (ADR 0011, point 1).
//
// A backend registers each public operation with the request and response
// types its handler encodes; the document reflects those types into JSON
// Schema, so a changed DTO changes the generated spec. Each backend commits the
// output at api/openapi.yaml and a drift test compares it with a fresh build.
// ValidateResponse checks a recorded handler response against the documented
// schema, which catches a handler that starts returning a different type.
package openapi

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// Version is the OpenAPI version every document declares.
const Version = "3.1.0"

// Document collects the operations of one backend.
type Document struct {
	info   Info
	errors []namedError
	ops    []Operation
}

type namedError struct {
	name, description string
	body              any
}

// DefaultError is the name of the error response component passed to New.
const DefaultError = "Error"

// New starts a document. errorBody is the backend's default error envelope.
func New(info Info, errorBody any) *Document {
	return &Document{info: info, errors: []namedError{{DefaultError, "Error envelope", errorBody}}}
}

// AddErrorResponse registers another error response component, for routes
// that still answer an older envelope; operations select it by name.
func (d *Document) AddErrorResponse(name, description string, body any) {
	d.errors = append(d.errors, namedError{name, description, body})
}

// Add registers operations in the order they should appear.
func (d *Document) Add(ops ...Operation) {
	d.ops = append(d.ops, ops...)
}

var pathParam = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// Build renders the document as plain maps, ready for YAML or JSON encoding.
func (d *Document) Build() map[string]any {
	schemas := newSchemaSet()
	paths := map[string]any{}
	for _, op := range d.ops {
		item, _ := paths[op.Path].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths[op.Path] = item
		}
		item[strings.ToLower(op.Method)] = buildOperation(op, schemas)
	}
	errResponses := map[string]any{}
	for _, e := range d.errors {
		errResponses[e.name] = map[string]any{
			"description": e.description,
			"content":     jsonContent("application/json", schemas.of(typeOf(e.body))),
		}
	}
	info := map[string]any{"title": d.info.Title, "version": d.info.Version}
	if d.info.Description != "" {
		info["description"] = d.info.Description
	}
	return map[string]any{
		"openapi":  Version,
		"info":     info,
		"security": []any{map[string]any{"bearerAuth": []any{}}},
		"paths":    paths,
		"components": map[string]any{
			"schemas": schemas.schemas,
			"securitySchemes": map[string]any{"bearerAuth": map[string]any{
				"type": "http", "scheme": "bearer", "bearerFormat": "JWT",
			}},
			"parameters": map[string]any{"HouseholdID": map[string]any{
				"name": "X-Household-ID", "in": "header", "required": true,
				"description": "Active household; membership is confirmed per request.",
				"schema":      map[string]any{"type": "string", "format": "uuid"},
			}},
			"responses": errResponses,
		},
	}
}

func buildOperation(op Operation, schemas *schemaSet) map[string]any {
	out := map[string]any{"operationId": op.ID, "summary": op.Summary}
	if op.Description != "" {
		out["description"] = op.Description
	}
	if len(op.Tags) > 0 {
		out["tags"] = op.Tags
	}
	if op.Public {
		out["security"] = []any{}
	}
	if params := buildParams(op, schemas); len(params) > 0 {
		out["parameters"] = params
	}
	if op.Request != nil {
		out["requestBody"] = map[string]any{
			"required": true,
			"content":  jsonContent(orJSON(op.RequestContentType), schemas.of(typeOf(op.Request))),
		}
	}
	responses := map[string]any{}
	for _, r := range op.Responses {
		responses[strconv.Itoa(r.Status)] = buildResponse(r, schemas)
	}
	errs := op.Errors
	if !op.Public {
		errs = append([]int{http.StatusUnauthorized}, errs...)
	}
	errName := op.ErrorResponse
	if errName == "" {
		errName = DefaultError
	}
	for _, code := range errs {
		responses[strconv.Itoa(code)] = map[string]any{"$ref": "#/components/responses/" + errName}
	}
	for name, codes := range op.MoreErrors {
		for _, code := range codes {
			responses[strconv.Itoa(code)] = map[string]any{"$ref": "#/components/responses/" + name}
		}
	}
	out["responses"] = responses
	return out
}

func buildParams(op Operation, schemas *schemaSet) []any {
	var params []any
	for _, m := range pathParam.FindAllStringSubmatch(op.Path, -1) {
		params = append(params, map[string]any{
			"name": m[1], "in": "path", "required": true, "schema": map[string]any{"type": "string"},
		})
	}
	if op.Household {
		params = append(params, map[string]any{"$ref": "#/components/parameters/HouseholdID"})
	}
	for _, q := range op.Query {
		p := map[string]any{"name": q.Name, "in": "query", "required": q.Required, "schema": schemas.of(typeOf(q.Type))}
		if q.Description != "" {
			p["description"] = q.Description
		}
		params = append(params, p)
	}
	return params
}

func buildResponse(r Response, schemas *schemaSet) map[string]any {
	desc := r.Description
	if desc == "" {
		desc = http.StatusText(r.Status)
	}
	out := map[string]any{"description": desc}
	if r.Body != nil {
		out["content"] = jsonContent(orJSON(r.ContentType), schemas.of(typeOf(r.Body)))
	}
	if len(r.Headers) > 0 {
		headers := map[string]any{}
		for name, hdesc := range r.Headers {
			headers[name] = map[string]any{"description": hdesc, "schema": map[string]any{"type": "string"}}
		}
		out["headers"] = headers
	}
	return out
}

func jsonContent(contentType string, schema map[string]any) map[string]any {
	return map[string]any{contentType: map[string]any{"schema": schema}}
}

func orJSON(contentType string) string {
	if contentType == "" {
		return "application/json"
	}
	return contentType
}
