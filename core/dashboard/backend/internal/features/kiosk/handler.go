package kiosk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"alfheim/go-shared/auth"
	"alfheim/go-shared/household"
)

// Path is the route of the summary.
const Path = "/api/v1/kiosk/summary"

// CacheControl lets the browser reuse an answer briefly but never share it.
const CacheControl = "private, max-age=5"

// Summarizer builds the summary for a caller.
type Summarizer interface {
	Summary(ctx context.Context, c Caller) Summary
}

// Handler serves the kiosk summary.
type Handler struct {
	svc Summarizer
	log *slog.Logger
}

// NewHandler returns the kiosk HTTP handler.
func NewHandler(svc Summarizer, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// RegisterRoutes mounts the summary for every household member. authMw
// validates the bearer token, householdMw confirms X-Household-ID.
func (h *Handler) RegisterRoutes(r chi.Router, authMw, householdMw func(http.Handler) http.Handler) {
	r.With(authMw, householdMw).Get(Path, h.Get)
}

// Get answers GET /api/v1/kiosk/summary, or 304 when the caller's ETag
// still matches, so a kiosk polling every few seconds stays cheap.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	hc, err := household.GetHousehold(r.Context())
	claims, claimsErr := auth.GetUserClaims(r.Context())
	if err != nil || claimsErr != nil {
		h.log.Error("kiosk summary without caller context; auth and RequireHousehold must run first")
		household.WriteHouseholdError(w, http.StatusInternalServerError, household.CodeHouseholdContextMissing, "household context is missing")
		return
	}
	body, err := json.Marshal(h.svc.Summary(r.Context(), Caller{
		HouseholdID: hc.HouseholdID, Subject: claims.Subject, AccessToken: claims.AccessToken,
	}))
	if err != nil {
		h.log.Error("kiosk summary encoding failed", slog.String("error", err.Error()))
		household.WriteHouseholdError(w, http.StatusInternalServerError, "internal_error", "the summary could not be built")
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", CacheControl)
	w.Header().Set("Vary", "Authorization, X-Household-ID")
	if matches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	// The status line is sent; a write error only means the client left.
	_, _ = w.Write(body)
}

// matches reports whether an If-None-Match header lists etag (or "*").
func matches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == etag || candidate == "*" {
			return true
		}
	}
	return false
}
