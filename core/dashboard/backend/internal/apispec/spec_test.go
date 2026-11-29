package apispec_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"alfheim/dashboard/internal/apispec"
	"alfheim/dashboard/internal/features/apps"
)

func passThrough(next http.Handler) http.Handler { return next }

// TestContractEnabledApps validates a live handler answer against the spec.
func TestContractEnabledApps(t *testing.T) {
	r := chi.NewRouter()
	apps.NewEnabledAppsHandler([]apps.AppItem{{ID: "chat"}}).RegisterRoutes(r, passThrough)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps/enabled", nil))
	if err := apispec.Document().ValidateResponse(http.MethodGet, "/api/v1/apps/enabled", rec.Code, rec.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}

// TestCommittedSpecIsCurrent is the drift gate: run `make openapi` after a
// contract change.
func TestCommittedSpecIsCurrent(t *testing.T) {
	if err := apispec.Document().CheckCommitted("../../api/openapi.yaml"); err != nil {
		t.Fatal(err)
	}
}
