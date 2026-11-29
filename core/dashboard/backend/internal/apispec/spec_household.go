package apispec

import (
	"net/http"

	"alfheim/dashboard/internal/features/integrations/homeassistant"
	"alfheim/dashboard/internal/features/integrations/media"
	"alfheim/dashboard/internal/features/launchers"
	"alfheim/dashboard/internal/features/plugins"
	"alfheim/go-shared/openapi"
)

// householdErrors are answered by the membership check on every household route.
var householdErrors = []int{http.StatusBadRequest, http.StatusForbidden, http.StatusServiceUnavailable}

func withErrors(extra ...int) []int {
	return append(append([]int{}, householdErrors...), extra...)
}

func householdOperations() []openapi.Operation {
	tags := []string{"launchers"}
	return []openapi.Operation{
		{
			Method: http.MethodGet, Path: "/api/v1/launchers", ID: "listLaunchers", Tags: tags, Household: true,
			Summary: "List the household's external app launchers",
			Query: []openapi.Param{
				{Name: "limit", Type: 0, Description: "Page size, 1-100 (default 100)"},
				{Name: "offset", Type: 0, Description: "Items to skip (default 0)"},
			},
			Responses: []openapi.Response{{Status: http.StatusOK, Body: launchers.ListResponse{}}},
			Errors:    withErrors(http.StatusUnprocessableEntity, http.StatusInternalServerError),
		},
		{
			Method: http.MethodPost, Path: "/api/v1/launchers", ID: "createLauncher", Tags: tags, Household: true,
			Summary: "Add a launcher (OWNER or ADMIN)", Request: launchers.LauncherRequest{},
			Responses: []openapi.Response{{Status: http.StatusCreated, Body: launchers.LauncherResponse{}}},
			Errors:    withErrors(http.StatusUnprocessableEntity, http.StatusInternalServerError),
		},
		{
			Method: http.MethodPut, Path: "/api/v1/launchers/{id}", ID: "updateLauncher", Tags: tags, Household: true,
			Summary: "Replace a launcher (OWNER or ADMIN)", Request: launchers.LauncherRequest{},
			Responses: []openapi.Response{{Status: http.StatusOK, Body: launchers.LauncherResponse{}}},
			Errors:    withErrors(http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusInternalServerError),
		},
		{
			Method: http.MethodDelete, Path: "/api/v1/launchers/{id}", ID: "deleteLauncher", Tags: tags, Household: true,
			Summary:   "Delete a launcher (OWNER or ADMIN)",
			Responses: []openapi.Response{{Status: http.StatusNoContent}},
			Errors:    withErrors(http.StatusNotFound, http.StatusInternalServerError),
		},
	}
}

func integrationOperations() []openapi.Operation {
	plugin := []openapi.Response{{Status: http.StatusOK, Body: plugins.PluginResponse{}}}
	return []openapi.Operation{
		{
			Method: http.MethodGet, Path: "/api/v1/integrations/plugins", ID: "listPlugins",
			Tags: []string{"plugins"}, Household: true, Summary: "List the plugin types and their household settings",
			Description: "Credentials are write-only and never returned; has_credentials tells whether some are stored.",
			Responses:   []openapi.Response{{Status: http.StatusOK, Body: plugins.ListResponse{}}},
			Errors:      withErrors(http.StatusInternalServerError),
		},
		{
			Method: http.MethodPut, Path: "/api/v1/integrations/plugins/{type}", ID: "updatePlugin",
			Tags: []string{"plugins"}, Household: true, Summary: "Configure a plugin (OWNER or ADMIN)",
			Request: plugins.UpdateRequest{}, Responses: plugin,
			Errors: withErrors(http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusInternalServerError, http.StatusBadGateway),
		},
		{
			Method: http.MethodPost, Path: "/api/v1/integrations/plugins/{type}/test", ID: "testPlugin",
			Tags: []string{"plugins"}, Household: true, Summary: "Run a plugin's health check now (OWNER or ADMIN)",
			Responses: plugin, Errors: withErrors(http.StatusNotFound, http.StatusInternalServerError),
		},
		{
			Method: http.MethodGet, Path: "/api/v1/integrations/media/now-playing", ID: "getNowPlaying",
			Tags: []string{"media"}, Household: true, Summary: "List what the household's media servers play",
			Description: "Each enabled media plugin reports its sessions; a failing source shows in sources[].status.",
			Responses:   []openapi.Response{{Status: http.StatusOK, Body: media.NowPlaying{}}},
			Errors:      withErrors(http.StatusInternalServerError),
		},
		{
			Method: http.MethodPost, Path: "/api/v1/integrations/media/{type}/sessions/{id}/{command}",
			ID: "controlMediaSession", Tags: []string{"media"}, Household: true,
			Summary:     "Send a playback command to a session (OWNER, ADMIN or MEMBER)",
			Description: "command is play_pause, next, previous or stop; allowed when the session reports can_control.",
			Responses:   []openapi.Response{{Status: http.StatusNoContent}},
			Errors: withErrors(http.StatusNotFound, http.StatusConflict,
				http.StatusInternalServerError, http.StatusBadGateway),
		},
		{
			Method: http.MethodGet, Path: homeassistant.BasePath + "/status", ID: "getHomeAssistantStatus",
			Tags: []string{"home-assistant"}, Household: true, Summary: "Get the Home Assistant plugin status",
			Responses: []openapi.Response{{Status: http.StatusOK, Body: homeassistant.StatusResponse{}}},
			Errors:    withErrors(http.StatusInternalServerError),
		},
		{
			Method: http.MethodGet, Path: homeassistant.BasePath + "/states", ID: "listHomeAssistantStates",
			Tags: []string{"home-assistant"}, Household: true, Summary: "Read the pinned Home Assistant entities",
			Responses: []openapi.Response{{Status: http.StatusOK, Body: homeassistant.StatesResponse{}}},
			Errors:    withErrors(http.StatusNotFound, http.StatusInternalServerError, http.StatusBadGateway),
		},
	}
}
