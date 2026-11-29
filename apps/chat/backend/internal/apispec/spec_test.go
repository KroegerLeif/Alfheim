package apispec_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alfheim/chat/internal/apispec"
	"alfheim/chat/internal/features/conversations"
	"alfheim/go-shared/auth"
	"alfheim/go-shared/household"
)

// fakeConversations embeds the interface so only the methods the tested
// routes call need an implementation; any other call panics.
type fakeConversations struct {
	conversations.Service
}

func (fakeConversations) ListConversations(context.Context, string, string) ([]conversations.ConversationResponseDTO, error) {
	title := "Groceries"
	return []conversations.ConversationResponseDTO{{ID: "c1", OwnerUserID: "u1", Title: &title, CreatedAt: time.Now(), UpdatedAt: time.Now()}}, nil
}

func (fakeConversations) ListMessages(context.Context, string, string, string) ([]conversations.MessageResponseDTO, error) {
	return []conversations.MessageResponseDTO{{
		ID: "m1", ConversationID: "c1", Role: conversations.RoleUser, Content: "hi",
		Attachments: []conversations.AttachmentSummaryDTO{{ID: "a1", MimeType: "image/png", SizeBytes: 3}},
		CreatedAt:   time.Now(),
	}}, nil
}

func scoped(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), auth.UserContextKey, &auth.UserClaims{Subject: "u1"})
		ctx = household.ContextWithHousehold(ctx, &household.HouseholdContext{HouseholdID: uuid.New(), Role: household.RoleMember, Subject: "u1"})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// TestContract validates live handler answers against the spec.
func TestContract(t *testing.T) {
	r := chi.NewRouter()
	conversations.NewHandler(fakeConversations{}).RegisterRoutes(r, scoped)
	doc := apispec.Document()
	for template, url := range map[string]string{
		"/api/v1/chat/conversations":               "/api/v1/chat/conversations",
		"/api/v1/chat/conversations/{id}/messages": "/api/v1/chat/conversations/c1/messages",
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", url, rec.Code, rec.Body)
		}
		if err := doc.ValidateResponse(http.MethodGet, template, rec.Code, rec.Body.Bytes()); err != nil {
			t.Fatalf("%s: %v", url, err)
		}
	}
}

// TestCommittedSpecIsCurrent is the drift gate: run `make openapi` after a
// contract change.
func TestCommittedSpecIsCurrent(t *testing.T) {
	if err := apispec.Document().CheckCommitted("../../api/openapi.yaml"); err != nil {
		t.Fatal(err)
	}
}
