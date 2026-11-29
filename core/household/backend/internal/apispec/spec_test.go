package apispec_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"alfheim/go-shared/auth"
	"alfheim/household/internal/apispec"
	"alfheim/household/internal/features/household"
	"alfheim/household/internal/features/profile"
)

// The fakes embed the interfaces so only the methods the documented routes
// call need an implementation; any other call panics and fails the test.
type fakeHouseholds struct {
	household.Service
	err error
}

func (f fakeHouseholds) GetUserHouseholds(context.Context, string) ([]household.HouseholdResponse, error) {
	return []household.HouseholdResponse{sampleHousehold(false)}, f.err
}

func (f fakeHouseholds) GetHouseholdDetails(context.Context, string, string) (*household.HouseholdResponse, error) {
	h := sampleHousehold(true)
	return &h, f.err
}

type fakeProfiles struct {
	profile.Service
}

func (fakeProfiles) SyncProfileFromClaims(context.Context, *auth.UserClaims) (*profile.Profile, error) {
	return &profile.Profile{ID: "u1", Email: "a@example.com", CreatedAt: time.Now(), UpdatedAt: time.Now()}, nil
}

func sampleHousehold(withMembers bool) household.HouseholdResponse {
	lat := 52.5
	h := household.HouseholdResponse{
		ID: "h1", Name: "Home", Slug: "home", OwnerID: "u1", Latitude: &lat, Role: "OWNER",
		IsDefault: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if withMembers {
		h.Members = []household.MemberResponse{{HouseholdID: "h1", UserID: "u1", Role: "OWNER", JoinedAt: time.Now()}}
	}
	return h
}

func router(households household.Service) http.Handler {
	authed := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), auth.UserContextKey, &auth.UserClaims{Subject: "u1"})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	r := chi.NewRouter()
	profile.NewHandler(fakeProfiles{}).RegisterRoutes(r, authed)
	household.NewHandler(households).RegisterRoutes(r, authed)
	return r
}

// TestContract calls every documented route and validates the answer against
// the spec, so a handler that changes its response shape fails here.
func TestContract(t *testing.T) {
	doc := apispec.Document()
	cases := []struct {
		template, url string
		svc           household.Service
		status        int
	}{
		{"/api/v1/profile/me", "/api/v1/profile/me", fakeHouseholds{}, http.StatusOK},
		{"/api/v1/households/me", "/api/v1/households/me", fakeHouseholds{}, http.StatusOK},
		{"/api/v1/households/me", "/api/v1/households/me", fakeHouseholds{err: errors.New("db")}, http.StatusInternalServerError},
		{"/api/v1/households/{id}", "/api/v1/households/h1", fakeHouseholds{}, http.StatusOK},
		{"/api/v1/households/{id}", "/api/v1/households/h1", fakeHouseholds{err: household.ErrHouseholdNotFound}, http.StatusNotFound},
		{"/api/v1/households/{id}", "/api/v1/households/h1", fakeHouseholds{err: household.ErrUnauthorizedHouseholdAccess}, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router(tc.svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.url, nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if err := doc.ValidateResponse(http.MethodGet, tc.template, rec.Code, rec.Body.Bytes()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestCommittedSpecIsCurrent is the drift gate: run `make openapi` after a
// contract change.
func TestCommittedSpecIsCurrent(t *testing.T) {
	if err := apispec.Document().CheckCommitted("../../api/openapi.yaml"); err != nil {
		t.Fatal(err)
	}
}
