// Package apispec declares the public contract of the household backend that
// native clients use (ADR 0011). `make openapi` writes it to api/openapi.yaml.
package apispec

import (
	"net/http"

	"alfheim/go-shared/openapi"
	"alfheim/household/internal/features/household"
	"alfheim/household/internal/features/profile"
	"alfheim/household/internal/shared/httpjson"
)

// Version is the contract version; bump it with every additive change.
const Version = "1.0.0"

// Document returns the OpenAPI document for the client-facing routes: the
// caller's profile, their households and one household's detail. The
// internal membership API (/internal/v1/...) is service-to-service only and
// is deliberately not part of this contract.
func Document() *openapi.Document {
	d := openapi.New(openapi.Info{
		Title:   "Alfheim household API",
		Version: Version,
		Description: "Households, memberships and profiles. A client lists the caller's households, " +
			"picks one and sends its id as X-Household-ID to the app APIs. The internal membership " +
			"API under /internal/v1 is not public.",
	}, httpjson.ErrorBody{})
	d.Add(
		openapi.Operation{
			Method: http.MethodGet, Path: "/api/v1/profile/me", ID: "getMyProfile", Tags: []string{"profile"},
			Summary:     "Get the caller's profile",
			Description: "Returns the profile, synchronised from the verified token claims.",
			Responses:   []openapi.Response{{Status: http.StatusOK, Body: profile.ResponseDTO{}}},
			Errors:      []int{http.StatusInternalServerError},
		},
		openapi.Operation{
			Method: http.MethodGet, Path: "/api/v1/households/me", ID: "listMyHouseholds", Tags: []string{"households"},
			Summary:     "List the caller's households",
			Description: "Every household the caller is a member of, with the caller's role and the default flag.",
			Responses:   []openapi.Response{{Status: http.StatusOK, Body: []household.HouseholdResponse{}}},
			Errors:      []int{http.StatusInternalServerError},
		},
		openapi.Operation{
			Method: http.MethodGet, Path: "/api/v1/households/{id}", ID: "getHousehold", Tags: []string{"households"},
			Summary:     "Get one household with its members",
			Description: "Only members of the household may read it.",
			Responses:   []openapi.Response{{Status: http.StatusOK, Body: household.HouseholdResponse{}}},
			Errors: []int{
				http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError,
			},
		},
	)
	return d
}
