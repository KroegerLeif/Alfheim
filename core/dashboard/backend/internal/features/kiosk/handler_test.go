package kiosk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alfheim/go-shared/auth"
	"alfheim/go-shared/household"
)

type fixedSummary struct {
	sum    Summary
	caller *Caller
}

func (f *fixedSummary) Summary(_ context.Context, c Caller) Summary {
	*f.caller = c
	return f.sum
}

var testHousehold = uuid.MustParse("11111111-1111-1111-1111-111111111111")

func withCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), auth.UserContextKey, &auth.UserClaims{Subject: "u1", AccessToken: "tok"})
		ctx = household.ContextWithHousehold(ctx, &household.HouseholdContext{HouseholdID: testHousehold, Role: household.RoleMember})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func passThrough(next http.Handler) http.Handler { return next }

func serve(t *testing.T, mw func(http.Handler) http.Handler, sum Summary, ifNoneMatch string) (*httptest.ResponseRecorder, Caller) {
	t.Helper()
	var caller Caller
	r := chi.NewRouter()
	NewHandler(&fixedSummary{sum: sum, caller: &caller}, discard()).RegisterRoutes(r, mw, passThrough)
	req := httptest.NewRequest(http.MethodGet, Path, nil)
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec, caller
}

func TestHandler_ServesSummaryWithETag(t *testing.T) {
	sum := Summary{Members: MembersSection{Status: StatusOK, Items: []Member{{Name: "Ann"}}}}
	rec, caller := serve(t, withCaller, sum, "")
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" || rec.Header().Get("Cache-Control") != CacheControl {
		t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
	}
	if caller.HouseholdID != testHousehold || caller.AccessToken != "tok" || caller.Subject != "u1" {
		t.Fatalf("caller = %+v, want the verified household and the caller's token", caller)
	}
	var got Summary
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Members.Items[0].Name != "Ann" {
		t.Fatalf("body = %s (%v)", rec.Body, err)
	}

	etag := rec.Header().Get("ETag")
	for _, header := range []string{etag, `"other", ` + etag, "W/" + etag, "*"} {
		again, _ := serve(t, withCaller, sum, header)
		if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
			t.Errorf("If-None-Match %q: status %d, want 304 with no body", header, again.Code)
		}
	}
	changed, _ := serve(t, withCaller, Summary{}, etag)
	if changed.Code != http.StatusOK || changed.Header().Get("ETag") == etag {
		t.Fatalf("a changed summary must answer 200 with a new ETag, got %d", changed.Code)
	}
}

func TestHandler_RequiresCallerContext(t *testing.T) {
	rec, _ := serve(t, passThrough, Summary{}, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 without caller context", rec.Code)
	}
}
