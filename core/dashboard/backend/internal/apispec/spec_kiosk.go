package apispec

import (
	"net/http"

	"alfheim/dashboard/internal/features/kiosk"
	"alfheim/go-shared/openapi"
)

func kioskOperations() []openapi.Operation {
	return []openapi.Operation{{
		Method: http.MethodGet, Path: kiosk.Path, ID: "getKioskSummary", Tags: []string{"kiosk"}, Household: true,
		Summary: "Get what is going on at home in one request",
		Description: "Members, today's chores, pinned Home Assistant entities, now playing and app health. " +
			"Each section reports ok, unavailable, disabled or not_installed; one slow source never fails the " +
			"response. Send the last ETag as If-None-Match to get 304 while nothing changed.",
		Responses: []openapi.Response{
			{Status: http.StatusOK, Body: kiosk.Summary{}, Headers: map[string]string{
				"ETag":          "Version of this summary; send it back as If-None-Match",
				"Cache-Control": kiosk.CacheControl,
			}},
			{Status: http.StatusNotModified, Description: "The summary did not change since the If-None-Match ETag"},
		},
		Errors: withErrors(http.StatusInternalServerError),
	}}
}
