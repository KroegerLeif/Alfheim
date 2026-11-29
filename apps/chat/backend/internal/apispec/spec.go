// Package apispec declares the public contract of the chat backend
// (ADR 0011). `make openapi` writes it to api/openapi.yaml.
package apispec

import (
	"net/http"

	"alfheim/chat/internal/features/attachments"
	"alfheim/chat/internal/features/conversations"
	"alfheim/go-shared/openapi"
)

// Version is the contract version; bump it with every additive change.
const Version = "1.0.0"

// householdError names the envelope the X-Household-ID check answers; the
// chat handlers still answer the legacy {"error","message"} body (#893).
const householdError = "HouseholdError"

// householdErrors are the statuses of the membership check on every route.
var householdErrors = map[string][]int{householdError: {http.StatusBadRequest, http.StatusForbidden, http.StatusServiceUnavailable}}

// sseDescription documents the event frames of the stream endpoint.
const sseDescription = "Server-Sent Events. `delta` carries {\"text\"}, `tool_call` a tool invocation, " +
	"`done` {\"usage\"} and `error` {\"message\"}; the stream ends after `done` or `error`."

// AttachmentUpload is the multipart form of POST /api/v1/chat/attachments.
type AttachmentUpload struct {
	File []byte `json:"file"`
}

// Document returns the OpenAPI document of the chat routes a client uses.
// The operator-only MCP server registry routes are not part of the contract.
func Document() *openapi.Document {
	d := openapi.New(openapi.Info{
		Title:   "Alfheim chat API",
		Version: Version,
		Description: "Conversations with ALFI, model blocks and attachments. Every route needs X-Household-ID; " +
			"the assistant reply to a posted message is read from the stream endpoint.",
	}, openapi.LegacyError{})
	d.AddErrorResponse(householdError, "Household check error envelope (ADR 0011)", openapi.ErrorEnvelope{})
	d.Add(conversationOperations()...)
	d.Add(modelBlockOperations()...)
	d.Add(
		op(http.MethodPost, "/api/v1/chat/attachments", "uploadAttachment", "attachments", "Upload an image or file for a message",
			AttachmentUpload{}, http.StatusCreated, attachments.AttachmentResponseDTO{}, http.StatusBadRequest,
			http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusInternalServerError),
		op(http.MethodGet, "/api/v1/chat/attachments/{id}", "getAttachment", "attachments", "Get attachment metadata",
			nil, http.StatusOK, attachments.AttachmentResponseDTO{}, http.StatusNotFound, http.StatusInternalServerError),
	)
	return d
}

// op builds a household-scoped operation; a nil body means no content.
func op(method, path, id, tag, summary string, req any, status int, body any, errs ...int) openapi.Operation {
	o := openapi.Operation{
		Method: method, Path: path, ID: id, Tags: []string{tag}, Summary: summary, Household: true,
		Request: req, Responses: []openapi.Response{{Status: status, Body: body}},
		Errors: errs, MoreErrors: householdErrors,
	}
	if _, multipart := req.(AttachmentUpload); multipart {
		o.RequestContentType = "multipart/form-data"
	}
	return o
}

func conversationOperations() []openapi.Operation {
	const tag = "conversations"
	conv := "/api/v1/chat/conversations/{id}"
	stream := op(http.MethodGet, conv+"/stream", "streamReply", tag, "Stream the assistant reply to the pending message",
		nil, http.StatusOK, "", http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity,
		http.StatusInternalServerError)
	stream.Responses[0].ContentType = "text/event-stream"
	stream.Responses[0].Description = sseDescription
	return []openapi.Operation{
		op(http.MethodGet, "/api/v1/chat/conversations", "listConversations", tag, "List the caller's conversations",
			nil, http.StatusOK, []conversations.ConversationResponseDTO{}, http.StatusInternalServerError),
		op(http.MethodPost, "/api/v1/chat/conversations", "createConversation", tag, "Start a conversation",
			conversations.CreateConversationRequest{}, http.StatusCreated, conversations.ConversationResponseDTO{},
			http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusInternalServerError),
		op(http.MethodDelete, conv, "deleteConversation", tag, "Delete a conversation",
			nil, http.StatusNoContent, nil, http.StatusNotFound, http.StatusForbidden, http.StatusInternalServerError),
		op(http.MethodGet, conv+"/messages", "listMessages", tag, "List a conversation's messages",
			nil, http.StatusOK, []conversations.MessageResponseDTO{}, http.StatusNotFound, http.StatusInternalServerError),
		op(http.MethodPost, conv+"/messages", "postMessage", tag, "Post a user message",
			conversations.CreateMessageRequest{}, http.StatusCreated, conversations.MessageResponseDTO{},
			http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError),
		stream,
	}
}
