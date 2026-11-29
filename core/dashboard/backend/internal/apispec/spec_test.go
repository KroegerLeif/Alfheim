package apispec_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"alfheim/dashboard/internal/apispec"
	"alfheim/dashboard/internal/features/apps"
	"alfheim/dashboard/internal/features/kiosk"
	"alfheim/go-shared/auth"
	"alfheim/go-shared/household"
	"github.com/google/uuid"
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

type kioskSummary struct{ sum kiosk.Summary }

func (k kioskSummary) Summary(context.Context, kiosk.Caller) kiosk.Summary { return k.sum }

// TestContractKioskSummary validates a full and an empty summary.
func TestContractKioskSummary(t *testing.T) {
	assignee := "a1"
	full := kiosk.Summary{
		Members: kiosk.MembersSection{Status: kiosk.StatusOK, Items: []kiosk.Member{{UserID: "u1", Name: "Ann"}}},
		Chores: kiosk.ChoresSection{Status: kiosk.StatusOK, Today: &kiosk.ChoresToday{
			Total: 1, Items: []kiosk.Chore{{ID: "i1", Title: "Dishes", AssignedTo: &assignee}},
		}},
		Home:   kiosk.HomeSection{Status: kiosk.StatusOK, Home: &kiosk.Home{Entities: []kiosk.Entity{{EntityID: "light.k"}}}},
		Media:  kiosk.MediaSection{Status: kiosk.StatusOK, Items: []kiosk.Playing{{Title: "Song"}}},
		Health: kiosk.HealthSection{Status: kiosk.StatusOK, Health: &kiosk.Health{Apps: map[string]string{"chores": "online"}}},
	}
	empty := kiosk.Summary{
		Members: kiosk.MembersSection{Status: kiosk.StatusUnavailable, Items: []kiosk.Member{}},
		Chores:  kiosk.ChoresSection{Status: kiosk.StatusNotInstalled},
		Home:    kiosk.HomeSection{Status: kiosk.StatusDisabled},
		Media:   kiosk.MediaSection{Status: kiosk.StatusDisabled, Items: []kiosk.Playing{}},
		Health:  kiosk.HealthSection{Status: kiosk.StatusUnavailable},
	}
	for name, sum := range map[string]kiosk.Summary{"full": full, "empty": empty} {
		r := chi.NewRouter()
		kiosk.NewHandler(kioskSummary{sum}, slog.New(slog.NewTextHandler(io.Discard, nil))).RegisterRoutes(r, withCaller, passThrough)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, kiosk.Path, nil))
		if err := apispec.Document().ValidateResponse(http.MethodGet, kiosk.Path, rec.Code, rec.Body.Bytes()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func withCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), auth.UserContextKey, &auth.UserClaims{Subject: "u1"})
		ctx = household.ContextWithHousehold(ctx, &household.HouseholdContext{HouseholdID: uuid.New()})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// TestCommittedSpecIsCurrent is the drift gate: run `make openapi` after a
// contract change.
func TestCommittedSpecIsCurrent(t *testing.T) {
	if err := apispec.Document().CheckCommitted("../../api/openapi.yaml"); err != nil {
		t.Fatal(err)
	}
}
