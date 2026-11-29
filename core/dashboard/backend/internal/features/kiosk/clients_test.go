package kiosk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

var caller = Caller{HouseholdID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), AccessToken: "user-token"}

// appServer answers fixed JSON per path and checks that every call carries
// the caller's token and verified household.
func appServer(t *testing.T, routes map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-token" || r.Header.Get("X-Household-ID") != caller.HouseholdID.String() {
			t.Errorf("%s: missing caller credentials: %v", r.URL.Path, r.Header)
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if raw, isRaw := body.(string); isRaw {
			_, _ = w.Write([]byte(raw))
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestChoresClient_TodayJoinsTemplateTitles(t *testing.T) {
	assignee := "33333333-3333-3333-3333-333333333333"
	srv := appServer(t, map[string]any{
		"/api/v1/chores/integrations/summary": map[string]any{
			"current_streak": 3, "today_completed_count": 1, "today_pending_count": 1, "today_total_count": 2,
			"today_chores": []map[string]any{
				{"id": "i1", "template_id": "t1", "status": "pending", "assigned_to": assignee, "points_awarded": 0},
				{"id": "i2", "template_id": "gone", "status": "completed", "points_awarded": 5},
			},
		},
		"/api/v1/chores/templates": []map[string]any{{"id": "t1", "name": "Dishes", "points": 10}},
	})
	got, err := ChoresClient{BaseURL: srv.URL, HTTP: srv.Client()}.Today(context.Background(), caller)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 || got.CurrentStreak != 3 || len(got.Items) != 2 {
		t.Fatalf("today = %+v", got)
	}
	if got.Items[0].Title != "Dishes" || got.Items[0].Points != 10 || *got.Items[0].AssignedTo != assignee {
		t.Errorf("first chore = %+v", got.Items[0])
	}
	if got.Items[1].Title != "" || got.Items[1].Points != 5 {
		t.Errorf("a chore of a deleted template keeps its points and has no title: %+v", got.Items[1])
	}
}

func TestChoresClient_Failures(t *testing.T) {
	for name, routes := range map[string]map[string]any{
		"summary missing": {"/api/v1/chores/templates": []any{}},
		"bad json":        {"/api/v1/chores/integrations/summary": "{", "/api/v1/chores/templates": []any{}},
	} {
		srv := appServer(t, routes)
		if _, err := (ChoresClient{BaseURL: srv.URL, HTTP: srv.Client()}).Today(context.Background(), caller); err == nil {
			t.Errorf("%s: error = nil", name)
		}
	}
	if _, err := (ChoresClient{BaseURL: "http://127.0.0.1:1", HTTP: http.DefaultClient}).Today(context.Background(), caller); err == nil {
		t.Error("unreachable chores must fail")
	}
	if _, err := (ChoresClient{BaseURL: "://bad", HTTP: http.DefaultClient}).Today(context.Background(), caller); err == nil {
		t.Error("a malformed base URL must fail")
	}
}

func TestHouseholdClient_MembersNamesAndAppIDs(t *testing.T) {
	uuidSub := "44444444-4444-4444-4444-444444444444"
	srv := appServer(t, map[string]any{
		"/api/v1/households/" + caller.HouseholdID.String(): map[string]any{"members": []map[string]any{
			{"user_id": uuidSub, "first_name": "Ann", "last_name": "Lee", "role": "OWNER", "avatar_url": "a.png"},
			{"user_id": "zitadel-123", "username": "bob", "role": "MEMBER"},
			{"user_id": "zitadel-456", "email": "c@example.com", "role": "GUEST"},
		}},
	})
	got, err := HouseholdClient{BaseURL: srv.URL, HTTP: srv.Client()}.Members(context.Background(), caller)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Name != "Ann Lee" || got[0].AppUserID != uuidSub || got[0].AvatarURL != "a.png" {
		t.Errorf("first member = %+v", got[0])
	}
	if got[1].Name != "bob" || got[1].AppUserID != appUserID("zitadel-123") || got[1].AppUserID == "zitadel-123" {
		t.Errorf("second member = %+v, want a derived app user id", got[1])
	}
	if got[2].Name != "c@example.com" {
		t.Errorf("third member = %+v", got[2])
	}

	srv = appServer(t, map[string]any{})
	if _, err := (HouseholdClient{BaseURL: srv.URL, HTTP: srv.Client()}).Members(context.Background(), caller); err == nil {
		t.Error("a non-200 answer must fail")
	}
}

func TestStatusMapsExplicitNotInstalled(t *testing.T) {
	s := NewService(Sources{}, 0, discard())
	if s.status("x", ErrNotInstalled) != StatusNotInstalled {
		t.Fatal("ErrNotInstalled must map to not_installed")
	}
}
