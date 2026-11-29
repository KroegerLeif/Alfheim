package apispec

import (
	"net/http"

	"alfheim/chat/internal/features/modelblocks"
	"alfheim/go-shared/openapi"
)

func modelBlockOperations() []openapi.Operation {
	const tag = "model-blocks"
	base := "/api/v1/chat/model-blocks"
	block := modelblocks.ResponseDTO{}
	write := []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError}
	putDefault := op(http.MethodPut, base+"/household-default", "saveHouseholdDefaultModelBlock", tag,
		"Create or update the household's default model block (OWNER or ADMIN)",
		modelblocks.HouseholdDefaultRequest{}, http.StatusOK, block, write...)
	putDefault.Responses = append(putDefault.Responses, openapi.Response{Status: http.StatusCreated, Body: block})
	return []openapi.Operation{
		op(http.MethodGet, base+"/household-default", "getHouseholdDefaultModelBlock", tag,
			"Get the household's default model block", nil, http.StatusOK, block,
			http.StatusNotFound, http.StatusInternalServerError),
		putDefault,
		op(http.MethodGet, base, "listModelBlocks", tag, "List the model blocks the caller can use",
			nil, http.StatusOK, []modelblocks.ResponseDTO{}, http.StatusInternalServerError),
		op(http.MethodPost, base, "createModelBlock", tag, "Create a model block",
			modelblocks.CreateRequest{}, http.StatusCreated, block, write...),
		op(http.MethodGet, base+"/{id}", "getModelBlock", tag, "Get a model block",
			nil, http.StatusOK, block, http.StatusNotFound, http.StatusInternalServerError),
		op(http.MethodPatch, base+"/{id}", "updateModelBlock", tag, "Update a model block the caller owns",
			modelblocks.UpdateRequest{}, http.StatusOK, block, write...),
		op(http.MethodDelete, base+"/{id}", "deleteModelBlock", tag, "Delete a model block the caller owns",
			nil, http.StatusNoContent, nil, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError),
		op(http.MethodPost, base+"/{id}/health-check", "checkModelBlockHealth", tag, "Probe a model block's provider now",
			nil, http.StatusOK, block, http.StatusNotFound, http.StatusInternalServerError),
		op(http.MethodPost, "/api/v1/chat/models/discover", "discoverModels", tag, "List the models a provider offers",
			modelblocks.DiscoverRequest{}, http.StatusOK, modelblocks.DiscoverResponse{},
			http.StatusBadRequest, http.StatusBadGateway, http.StatusInternalServerError),
	}
}
