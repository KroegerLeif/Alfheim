// Package apispec declares the public contract of the dashboard backend
// (ADR 0011). `make openapi` writes it to api/openapi.yaml.
package apispec

import (
	"net/http"

	"alfheim/dashboard/internal/features/apphealth"
	"alfheim/dashboard/internal/features/apps"
	"alfheim/dashboard/internal/features/capabilities"
	"alfheim/go-shared/openapi"
)

// Version is the contract version; bump it with every additive change.
const Version = "1.0.0"

// legacyError names the {"error","message"} body the apps routes still answer.
const legacyError = "LegacyError"

// Document returns the OpenAPI document of the dashboard's client-facing
// routes. Operator-only telemetry, the Home Assistant webhook and automation
// admin routes and the MCP proxy are not part of the contract.
func Document() *openapi.Document {
	d := openapi.New(openapi.Info{
		Title:   "Alfheim dashboard API",
		Version: Version,
		Description: "App tiles, household launchers, integration plugins, the media and Home Assistant " +
			"read models and the kiosk summary. Household-scoped routes need X-Household-ID; membership is confirmed per request.",
	}, openapi.ErrorEnvelope{})
	d.AddErrorResponse(legacyError, "Legacy error body, replaced by the envelope in #893", openapi.LegacyError{})
	d.Add(appOperations()...)
	d.Add(householdOperations()...)
	d.Add(integrationOperations()...)
	d.Add(kioskOperations()...)
	return d
}

func appOperations() []openapi.Operation {
	ok := func(body any) []openapi.Response { return []openapi.Response{{Status: http.StatusOK, Body: body}} }
	tags := []string{"apps"}
	return []openapi.Operation{
		{
			Method: http.MethodGet, Path: "/api/v1/apps", ID: "listDashboardApps", Tags: tags,
			Summary: "List the caller's app tiles", Responses: ok(apps.DashboardAppsResponse{}),
			Errors: []int{http.StatusInternalServerError}, ErrorResponse: legacyError,
		},
		{
			Method: http.MethodGet, Path: "/api/v1/apps/enabled", ID: "listEnabledApps", Tags: tags,
			Summary:     "List the installed optional apps",
			Description: "Registry ids of the Tier-1 apps this installation runs (ALFHEIM_ENABLED_APPS).",
			Responses:   ok(apps.EnabledAppsResponse{}),
		},
		{
			Method: http.MethodGet, Path: "/api/v1/apps/health", ID: "getAppHealth", Tags: tags,
			Summary: "Get the cached health of every app backend", Responses: ok(apphealth.Snapshot{}),
		},
		{
			Method: http.MethodGet, Path: "/api/v1/user/capabilities", ID: "getCapabilities", Tags: []string{"user"},
			Summary: "Get what the caller may see", Responses: ok(capabilities.Response{}),
		},
		{
			Method: http.MethodGet, Path: "/api/v1/user/preferences", ID: "getUserPreferences", Tags: []string{"user"},
			Summary: "Get the caller's dashboard preferences", Responses: ok(apps.UserPreferences{}),
			Errors: []int{http.StatusInternalServerError}, ErrorResponse: legacyError,
		},
		{
			Method: http.MethodPut, Path: "/api/v1/user/preferences", ID: "updateUserPreferences", Tags: []string{"user"},
			Summary: "Replace the caller's hidden tiles", Request: apps.UpdateUserPreferencesRequest{},
			Responses: ok(apps.UserPreferences{}),
			Errors:    []int{http.StatusBadRequest, http.StatusInternalServerError}, ErrorResponse: legacyError,
		},
	}
}
